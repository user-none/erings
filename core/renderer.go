// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/screen"
	"github.com/user-none/erings/internal/hostgpu/backend"
)

// A frameRenderer produces the frame from the records the walk
// builds: the row records, the memory pages, and the VDP1 buffer.
// The walk calls it at its points, on the walker goroutine, and
// neither renderer changes the walk's schedule.
// The software renderer renders each row at its render point, in
// parallel with the SH-2 goroutines, and has nothing to do at the end
// of the display or the frame. The GPU renderer binds the VDP1 device
// half the rows sample and takes the memory pages at the render
// point, takes the VDP1's entries after every tick, and renders on
// the host GPU in batches of rows submitted during the display,
// waiting for the last during the vertical blank of the same frame.
// Neither is ever a frame behind.
type frameRenderer interface {
	// beginFrame runs at the frame change, after the VDP2's BeginFrame.
	beginFrame()
	// beginLine runs at row y's setup point, right after BeginLine
	// prepared the row, with the VDP2's state and memory as the row
	// setup read them.
	beginLine(y int)
	// renderLine runs at row y's render point, the end of its line,
	// after BeginLine prepared the row.
	renderLine(y int)
	// vdp1Line runs after the VDP1's tick of every line of the frame,
	// active or blank, before the row's render point.
	vdp1Line(line int)
	// endDisplay runs as the last active line ends, before the VDP1's
	// end-of-display work.
	endDisplay()
	// endFrame runs after the walk's last line.
	endFrame()
	// syncPair brings the CPU pair up to date with the device pair
	// through line, on the walker: the entries and pages appended
	// since the last take are taken and submitted, the submissions
	// waited for, and both device halves copied into the buffers they
	// mirror. A renderer with no device pair does nothing.
	syncPair(line int)
	// err reports a runtime failure since the last call and clears it.
	err() error
	// close releases what the renderer holds.
	close()
	// backend names what draws the frame, for display: Software, or
	// the GPU API the device is opened on.
	backend() string
	// device names the renderer's device, or is empty for a renderer
	// with none.
	device() string
	// framebuffer is the RGBA bytes of the frame the frontend reads.
	framebuffer() []byte
	// framebufferStride is the frame's row stride in bytes.
	framebufferStride() int
	// displayHeight is the frame's displayed rows.
	displayHeight() int
}

// framebufferBytes is a byte view of an output frame buffer's words,
// whose bytes are R, G, B, A on a little-endian host.
func framebufferBytes(f compute.Framebuffer) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&f[0])), len(f)*4)
}

// blankFramebuffer fills the first words of an output frame buffer
// with opaque black.
func blankFramebuffer(f compute.Framebuffer, words int) {
	for i := range f[:words] {
		f[i] = frameBlack
	}
}

// growFramebuffer returns f when it holds words words, and otherwise
// a black output frame buffer of words words in its place.
func growFramebuffer(f compute.Framebuffer, words int) compute.Framebuffer {
	if len(f) >= words {
		return f
	}
	f = make(compute.Framebuffer, words)
	blankFramebuffer(f, words)
	return f
}

// growRenderBuffers gives the host render buffers of a renderer on the
// walker the lengths bufferSizes names for the frame v latched at its
// configured scale shift and slots row slots: each layer and line
// color buffer of in that is shorter is replaced, and the output frame
// buffer f is returned grown (growFramebuffer). The layer and line
// color buffers hold only the rows in flight, so nothing is copied. It
// returns the frame buffer and the sizes.
func growRenderBuffers(v *VDP2, slots int, in *screen.CompositeInputs, f compute.Framebuffer) (compute.Framebuffer, renderSizes) {
	s := bufferSizes(v.enhance.cfg.shift, slots, v.frame.width, v.DisplayHeight(), 0, v.rowFactor(), v.sampleFactor(), false)
	for i := range in.Layers {
		if len(in.Layers[i]) < s.layerWords {
			in.Layers[i] = make(compute.Layer, s.layerWords)
		}
	}
	for i := range in.LineColors {
		if len(in.LineColors[i]) < s.lineColorBytes {
			in.LineColors[i] = make(compute.LineColor, s.lineColorBytes)
		}
	}
	return growFramebuffer(f, s.framebufferWords), s
}

// Renderer selects how frames are produced.
type Renderer int

const (
	// RendererSoftware renders on the CPU as the walker walks.
	RendererSoftware Renderer = iota
	// RendererGPU renders the frame on the host GPU after the display,
	// from the same records.
	RendererGPU
)

// upscaleNames are the upscale option's values in scale order: index
// i names the scale 1 << i, the shift the enhanced renderers take.
var upscaleNames = [...]string{"1x", "2x", "4x", "8x", "16x"}

// UpscaleNames lists the upscale option's values, "1x" through "16x".
func UpscaleNames() []string { return append([]string(nil), upscaleNames[:]...) }

// SetUpscale selects the scale the frame renders at by its option
// value, "1x" through "16x": at 1x with every other enhancement off
// the accurate renderers render at the native resolution, and
// otherwise the enhanced renderers render at the scale on both axes.
// A request for the active scale does nothing. A change reopens the
// active renderer at the new scale, so it is made before the first
// frame; a GPU failure on the reopen falls back to software and
// returns the reason.
func (e *Emulator) SetUpscale(name string) error {
	shift := -1
	for i, n := range upscaleNames {
		if n == name {
			shift = i
		}
	}
	if shift < 0 {
		return fmt.Errorf("unknown upscale %q (1x, 2x, 4x, 8x, or 16x)", name)
	}
	if uint32(shift) == e.enhance.shift {
		return nil
	}
	e.enhance.shift = uint32(shift)
	return e.openRenderer(e.rendererMode, e.renderer.backend(), nil)
}

// SetDeinterlace turns deinterlacing on or off. With it on, the
// enhanced renderers render both parities of each field under
// double-density interlace, so the frame has no comb. A request for
// the active state does nothing. A change reopens the renderer, which
// at 1x switches between the accurate and enhanced renderers. It must
// be made before the first frame, because the row stores grow only at
// the geometry change that first shows double-density interlace
// (VDP2.latchRecordsPerLine). A GPU failure on the reopen falls back
// to software and returns the reason.
func (e *Emulator) SetDeinterlace(on bool) error {
	if on == e.enhance.deinterlace {
		return nil
	}
	e.enhance.deinterlace = on
	return e.openRenderer(e.rendererMode, e.renderer.backend(), nil)
}

// SetMeshTransparency turns mesh transparency on or off, both its VDP1
// and VDP2 parts (enhanceConfig). With it on, the enhanced renderers
// show a VDP1 mesh draw or a VDP2 50% checker as a 50% blend instead of
// a checkerboard. A request for the active state does nothing. A change
// reopens the renderer, which at 1x switches between the accurate and
// enhanced renderers. A GPU failure on the reopen falls back to
// software and returns the reason.
func (e *Emulator) SetMeshTransparency(on bool) error {
	if on == e.enhance.meshVDP1 && on == e.enhance.meshVDP2 {
		return nil
	}
	e.enhance.meshVDP1, e.enhance.meshVDP2 = on, on
	return e.openRenderer(e.rendererMode, e.renderer.backend(), nil)
}

// SetExpandedColor turns expanded color on or off, both its VDP2 range
// expansion and its VDP1 8-bit colors (enhanceConfig). With it on, the
// enhanced renderers use the full 8-bit range for 5-bit colors and
// keep the precision of the VDP1's shading and blending. A request
// for the active state does nothing. A change reopens the renderer,
// which at 1x switches between the accurate and enhanced renderers. A
// GPU failure on the reopen falls back to software and returns the
// reason.
func (e *Emulator) SetExpandedColor(on bool) error {
	if on == e.enhance.expandRange && on == e.enhance.wideVDP1 {
		return nil
	}
	e.enhance.expandRange, e.enhance.wideVDP1 = on, on
	return e.openRenderer(e.rendererMode, e.renderer.backend(), nil)
}

// RendererNames lists the renderer option's values: the backends the
// GPU renderer can run on in this build, the platform's default first
// (backend.Names), then Software.
func RendererNames() []string { return append(backend.Names(), softwareBackend) }

// WarmGPU starts every GPU backend's one-time process setup in the
// background (backend.Warm) and returns at once, so the first game
// opened on a GPU backend does not wait for it. An application calls
// it once at startup.
func WarmGPU() { backend.Warm() }

// defaultBackend is the platform's default backend, or empty where
// the build has none.
func defaultBackend() string {
	if names := backend.Names(); len(names) > 0 {
		return names[0]
	}
	return ""
}

// rendererFor maps a renderer option value to its mode and, for GPU
// mode, the backend; ok is false for a value RendererNames does not
// list.
func rendererFor(value string) (mode Renderer, b string, ok bool) {
	if value == softwareBackend {
		return RendererSoftware, "", true
	}
	if slices.Contains(backend.Names(), value) {
		return RendererGPU, value, true
	}
	return 0, "", false
}

// setRenderer selects the mode, and for GPU mode the backend, before
// the first frame. A request for the active mode, on the active
// backend for GPU mode, does nothing. Otherwise the mode's renderer
// opens in place of the active one (openRenderer), reporting a GPU
// build's progress to sp when it is not nil.
func (e *Emulator) setRenderer(mode Renderer, b string, sp *startProgress) error {
	if mode == e.rendererMode && (mode != RendererGPU || b == e.renderer.backend()) {
		return nil
	}
	return e.openRenderer(mode, b, sp)
}

// openRenderer closes the active renderer and opens the mode's, GPU
// mode on backend b, with the enhancement configuration, which the
// VDP2 is given first so the renderer and the shared derivation code
// read it. The active renderer closes before the next opens, so its
// device and buffers are released before another device is opened. GPU
// mode initializes synchronously (device, pipeline build, buffers); on
// any failure software becomes active and the reason is returned. With
// any enhancement on, GPU mode opens the enhanced GPU renderer and
// software mode the enhanced software renderer, which a GPU failure
// falls back to; with every enhancement off, the accurate renderers.
// A GPU build's progress is reported to sp when it is not nil.
func (e *Emulator) openRenderer(mode Renderer, b string, sp *startProgress) error {
	e.renderer.close()
	e.renderer = nil
	e.vdp2.setEnhance(e.enhance)
	var err error
	if mode == RendererGPU {
		// A platform with no backend gives an empty name, whose open
		// fails at once; no progress is reported for it, since the
		// stage texts would have no backend name.
		if b == "" {
			sp = nil
		}
		sp.setBackend(b)
		var r frameRenderer
		if !e.enhance.enabled() {
			r, err = openGPURenderer(e.vdp2, e.vdp1, b, sp)
		} else {
			r, err = openEnhancedGPURenderer(e.vdp2, e.vdp1, b, sp)
		}
		if err == nil {
			e.renderer, e.rendererMode = r, RendererGPU
			// The GPU renderer's device draws the pair; the walk
			// charges cycles without drawing until a CPU read of the
			// frame buffer asks for the pair (servicePair). The
			// enhanced one draws a pair of its own, and the walk
			// keeps the CPU pair.
			e.vdp1.setPairKept(e.enhance.enabled())
			return nil
		}
		err = gpuError(b, err)
	}
	e.useSoftwareRenderer()
	return err
}

// useSoftwareRenderer makes the software renderer the active one: the
// accurate renderer with every enhancement off, the enhanced renderer
// with any on, at the configuration the VDP2 already holds: the one
// openRenderer gave it, or the zero configuration of a new emulator.
// The walk keeps the CPU pair from here on. After a runtime failure
// the pair is stale until the next frame change and the draws behind
// it: the device's draws never reached it, and the CPU's frame buffer
// writes made while the pair was not kept went to the shadow alone
// (fbWriteTarget) and are not brought back.
func (e *Emulator) useSoftwareRenderer() {
	if e.renderer != nil {
		e.renderer.close()
	}
	if !e.enhance.enabled() {
		e.renderer = newSoftwareRenderer(e.vdp2)
	} else {
		e.renderer = newEnhancedRenderer(e.vdp2, e.vdp1)
	}
	e.rendererMode = RendererSoftware
	e.vdp1.setPairKept(true)
}

// Renderer reports the active renderer.
func (e *Emulator) Renderer() Renderer { return e.rendererMode }

// softwareBackend is the backend name of the software renderers.
const softwareBackend = "Software"

// RendererName describes the active renderer for logs: the backend,
// the scale above native, and the device when there is one, as
// "Software 2x" or "Vulkan (NVIDIA GeForce RTX 5060)".
func (e *Emulator) RendererName() string {
	info := e.RenderInfo()
	name := info.Backend
	if info.Scale > 1 {
		name += fmt.Sprintf(" %dx", info.Scale)
	}
	if info.Device != "" {
		name += " (" + info.Device + ")"
	}
	return name
}

// RenderInfo describes the active renderer for display: what draws
// the frame, Software or the GPU API in use, the device's name (empty
// for software), and the scale the frame renders at, 1 for native.
type RenderInfo struct {
	Backend string
	Device  string
	Scale   int
}

// RenderInfo returns the active renderer's description.
func (e *Emulator) RenderInfo() RenderInfo {
	return RenderInfo{Backend: e.renderer.backend(), Device: e.renderer.device(), Scale: 1 << e.enhance.shift}
}

// GPUError reports the runtime failure that switched the session to
// software, or nil.
func (e *Emulator) GPUError() error { return e.rendererErr }

// rendererFailed switches the emulator to software for the rest of
// the session after a runtime failure of the active GPU renderer
func (e *Emulator) rendererFailed(err error) {
	e.rendererErr = errors.Join(e.rendererErr, gpuError(e.renderer.backend(), err))
	e.useSoftwareRenderer()
}

// gpuError places a GPU renderer's failure, at open or at run time:
// the GPU renderer and the backend it runs on.
func gpuError(b string, err error) error {
	return fmt.Errorf("GPU renderer (%s): %w", b, err)
}
