// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"fmt"
	"testing"
	"unsafe"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/internal/hostgpu"
	"github.com/user-none/erings/internal/hostgpu/backend"
	"github.com/user-none/erings/internal/hostgpu/devicetest"
)

// The generation passes over the benchmark scenes. Each scene is
// drawn by the walk, then its ops are drawn again by the generate
// entries,
// the tag pass and the write pass, and the two frame buffers are
// compared. The scenes whose ops all replace are the ones the two
// passes reproduce; a scene with a destination-reading op is drawn
// for its cost and not compared.

// vdp1GenerateThreads is the threads a device gives a group across
// its op in the device runs, whole workgroups of the group size.
var vdp1GenerateThreads = [...]int{128, 512, 1024}

// vdp1GenerateInput is a benchmark scene drawn by the walk: the VDP1
// after the draw, the draw buffer as the frame change left it before
// the draw, and the frame's ops.
type vdp1GenerateInput struct {
	name string
	v    *VDP1
	pre  []byte
	ops  []draw.DrawOp
}

// vdp1GenerateScene draws a scene through the walk in one call, one
// entry per op, and keeps what a device draw of the same ops starts
// from.
func vdp1GenerateScene(s benchVDP1Scene) vdp1GenerateInput {
	v := s.build()
	benchVDP1Change(v)
	pre := append([]byte(nil), v.drawFB...)
	v.TickSystemCycles(benchVDP1Budget)
	return vdp1GenerateInput{name: s.name, v: v, pre: pre, ops: v.ops}
}

// vdp1GenerateSceneWalker draws a scene through the walk a scanline
// at a time, so the list holds the entries the walk closes at every
// line it is inside an op, and keeps what a device draw of those
// entries starts from.
func vdp1GenerateSceneWalker(s benchVDP1Scene) vdp1GenerateInput {
	v := s.build()
	benchVDP1Change(v)
	pre := append([]byte(nil), v.drawFB...)
	for i := 0; i < benchVDP1WalkerMaxTicks && v.drawActive; i++ {
		v.TickSystemCycles(benchVDP1WalkerTick)
	}
	return vdp1GenerateInput{name: s.name, v: v, pre: pre, ops: v.ops}
}

// vdp1GenerateExtraScenes are scenes the generate tests draw beyond
// the benchmark scenes, each separating one path of the passes from
// the others: an erase on an 8-bit frame buffer stores bytes where
// the benchmark's erase stores halfwords, an RGB sprite without
// Gouraud reads 16-bit texels with no Gouraud step, an 8bpp sprite
// with Gouraud takes the Gouraud step on byte texels, 8bpp sprites
// on an 8-bit frame buffer store bytes in the write pass, and a
// polygon and a distorted sprite whose side edges round a half-way
// position apart draw a connecting line one dot longer than the
// longer of A-B and D-C, which the passes' chunks must still cover.
func vdp1GenerateExtraScenes() []benchVDP1Scene {
	grid := func(setup func(v *VDP1), cols, rows int, dx, dy int16, f func(x, y int16) benchCmd) func() *VDP1 {
		return func() *VDP1 {
			v, l := benchVDP1()
			setup(v)
			benchGrid(l, cols, rows, dx, dy, f)
			l.end()
			return v
		}
	}
	none := func(v *VDP1) {}
	fb8 := func(v *VDP1) { v.Write(0x00, 0x0001) }
	return append([]benchVDP1Scene{
		{name: "erase full frame 8-bit", build: func() *VDP1 {
			v, l := benchVDP1()
			fb8(v)
			v.Write(0x06, 0x8421)
			v.Write(0x08, 0x0000)
			v.Write(0x0A, 0x80FF)
			l.end()
			return v
		}},
		{name: "normal sprite RGB", build: grid(none, 12, 7, 26, 30, func(x, y int16) benchCmd {
			return benchCmd{pmod: 5 << 3, srca: benchTexRGB / 8, size: benchSize32, xa: x, ya: y}
		})},
		{name: "normal sprite 8bpp gouraud", build: grid(none, 12, 7, 26, 30, func(x, y int16) benchCmd {
			return benchCmd{pmod: 4<<3 | 4, colr: 0x0100, srca: benchTex8 / 8, size: benchSize32, xa: x, ya: y, grda: benchGRDA}
		})},
		{name: "normal sprite 8bpp on 8-bit frame buffer", build: grid(fb8, 12, 7, 26, 30, benchNormal8)},
		{name: "rounded connecting lines", build: func() *VDP1 {
			v, l := benchVDP1()
			l.add(benchCmd{ctrl: 0x0004, colr: 0x83E0, xa: 0, ya: 0, xb: 31, yb: 0, xc: 32, yc: 10, xd: 1, yd: 10})
			l.add(benchCmd{ctrl: 0x0002, pmod: 5 << 3, srca: benchTexRGB / 8, size: benchSize32,
				xa: 40, ya: 0, xb: 71, yb: 0, xc: 72, yc: 10, xd: 41, yd: 10})
			l.end()
			return v
		}},
	}, vdp1DirectStoreScenes()...)
}

// vdp1DirectStoreScenes are scenes for the store pass's direct dot
// store, which the generate tests and the enhanced VDP1 tests both
// draw: a 16-color distorted sprite with Gouraud, transparent dots
// drawn, end codes off, and high speed shrink, at sizes that shrink
// and enlarge the character; CC 0 scaled and normal sprites partly
// outside the system clip in rows and columns; half luminance with and
// without Gouraud on polygons and sprites; MSB-on sprites and polygons;
// and half luminance and MSB-on on distorted sprites, scaled sprites,
// polylines, and lines, the unshaded direct stores of each remaining
// form.
func vdp1DirectStoreScenes() []benchVDP1Scene {
	return []benchVDP1Scene{
		{name: "distorted sprite CLUT gouraud SPD ECD off HSS", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 6, 4, 52, 54, func(x, y int16) benchCmd {
				w := 8 + x/4
				return benchCmd{ctrl: 0x0002, pmod: 1<<3 | 4 | 0x40 | 0x80 | 0x1000, colr: benchCLUT / 8,
					srca: benchTex4 / 8, size: benchSize16, grda: benchGRDA,
					xa: x + 2, ya: y, xb: x + 2 + w, yb: y + 3, xc: x + w, yc: y + 40, xd: x, yd: y + 36}
			})
			l.end()
			return v
		}},
		{name: "scaled sprite clipped", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 4, 3, 100, 100, func(x, y int16) benchCmd { return benchScaled(x-24, y-30, 56, 60) })
			l.end()
			return v
		}},
		{name: "normal sprite clipped", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 3, 3, 156, 110, func(x, y int16) benchCmd { return benchNormal8(x-12, y-14) })
			l.end()
			return v
		}},
		{name: "half luminance", build: func() *VDP1 {
			v, l := benchVDP1()
			l.add(benchPolygon(10, 10, 2, 0x83FF))
			l.add(benchPolygon(110, 60, 6, 0xFC1F))
			benchGrid(l, 6, 1, 40, 0, func(x, y int16) benchCmd {
				return benchCmd{pmod: 5<<3 | 2, srca: benchTexRGB / 8, size: benchSize32, xa: x, ya: y + 180}
			})
			benchGrid(l, 6, 1, 40, 0, func(x, y int16) benchCmd {
				return benchCmd{ctrl: 0x0002, pmod: 4<<3 | 6, colr: 0x0100, srca: benchTex8 / 8, size: benchSize32,
					grda: benchGRDA, xa: x + 4, ya: y + 120, xb: x + 34, yb: y + 122, xc: x + 32, yc: y + 160, xd: x + 2, yd: y + 156}
			})
			l.end()
			return v
		}},
		{name: "MSB on", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 8, 3, 38, 40, func(x, y int16) benchCmd {
				c := benchNormal8(x, y)
				c.pmod |= 0x8000
				return c
			})
			l.add(benchPolygon(20, 130, 0x8000, 0x03E0))
			l.end()
			return v
		}},
		{name: "distorted sprite half luminance and MSB on", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 6, 2, 50, 70, func(x, y int16) benchCmd { return benchDistorted(x+4, y, 2) })
			benchGrid(l, 6, 1, 50, 0, func(x, y int16) benchCmd { return benchDistorted(x+4, y+150, 0x8000) })
			l.end()
			return v
		}},
		{name: "scaled sprite half luminance and MSB on", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 4, 2, 80, 60, func(x, y int16) benchCmd {
				c := benchScaled(x, y, 72, 50)
				c.pmod |= 2
				return c
			})
			benchGrid(l, 4, 1, 80, 0, func(x, y int16) benchCmd {
				c := benchScaled(x, y+130, 72, 50)
				c.pmod |= 0x8000
				return c
			})
			l.end()
			return v
		}},
		{name: "lines half luminance and MSB on", build: func() *VDP1 {
			v, l := benchVDP1()
			benchGrid(l, 6, 2, 50, 50, func(x, y int16) benchCmd {
				c := benchPolyline(x+2, y)
				c.pmod = 2
				return c
			})
			benchGrid(l, 6, 1, 50, 0, func(x, y int16) benchCmd {
				c := benchPolyline(x+2, y+110)
				c.pmod = 0x8000
				return c
			})
			for i := int16(0); i < 40; i++ {
				l.add(benchCmd{ctrl: 0x0006, pmod: 2, colr: 0xFC1F, xa: i * 8, ya: 0, xb: 319 - i*8, yb: 223})
				l.add(benchCmd{ctrl: 0x0006, pmod: 0x8000, colr: 0x03FF, xa: 0, ya: i * 5, xb: 319, yb: 223 - i*5})
			}
			l.end()
			return v
		}},
	}
}

// vdp1GenerateScenes is every scene the generate tests draw: the
// benchmark scenes, then the extra scenes.
func vdp1GenerateScenes() []benchVDP1Scene {
	return append(benchVDP1Scenes(), vdp1GenerateExtraScenes()...)
}

// replaceClass reports whether every op's dots replace, the class the
// two passes draw as the walk does.
func replaceClass(ops []draw.DrawOp) bool {
	for i := range ops {
		if draw.ReadsDestination(&ops[i].Pixel) {
			return false
		}
	}
	return true
}

// firstDiff is the index of the first differing byte, or -1.
func firstDiff(a, b []byte) int {
	for i := range a {
		if i >= len(b) || a[i] != b[i] {
			return i
		}
	}
	if len(b) > len(a) {
		return len(a)
	}
	return -1
}

// TestVDP1GenerateMatchesWalk runs the two passes and the resolve as
// Go loops over every benchmark scene with a group's threads in an
// order a device would never choose, the tag pass backwards and the
// write pass forwards, and holds the frame buffer equal to the
// walk's. The passes are order-free by construction, so any thread
// order must give the walk's picture. The scene is drawn both in one
// call, an entry per op, and a scanline at a time, the entries the
// walk closes at every line it is inside an op.
func TestVDP1GenerateMatchesWalk(t *testing.T) {
	for _, s := range vdp1GenerateScenes() {
		for _, form := range []struct {
			name  string
			scene func(benchVDP1Scene) vdp1GenerateInput
		}{{"one call", vdp1GenerateScene}, {"walker", vdp1GenerateSceneWalker}} {
			in := form.scene(s)
			if len(in.ops) == 0 {
				continue
			}
			t.Run(s.name+"/"+form.name, func(t *testing.T) {
				vdp1GenerateMatch(t, in)
			})
		}
	}
}

// generateFunc is a generate entry point's function.
type generateFunc func(b *draw.Buffers, entry *draw.DrawOp, t, n, g uint32)

// generateFuncs is the function each generate entry constant runs,
// for the Go runs of the passes.
var generateFuncs = map[int]generateFunc{
	entryGenerateSpriteTag:              draw.GenerateSpriteTag,
	entryGenerateSpriteWrite:            draw.GenerateSpriteWrite,
	entryGenerateQuadTag:                draw.GenerateQuadTag,
	entryGenerateQuadWrite:              draw.GenerateQuadWrite,
	entryGenerateQuadScaledTag:          draw.GenerateQuadScaledTag,
	entryGenerateQuadScaledWrite:        draw.GenerateQuadScaledWrite,
	entryGenerateQuadScaledFlatTag:      draw.GenerateQuadScaledFlatTag,
	entryGenerateQuadScaledFlatWrite:    draw.GenerateQuadScaledFlatWrite,
	entryGenerateSegmentTag:             draw.GenerateSegmentTag,
	entryGenerateSegmentWrite:           draw.GenerateSegmentWrite,
	entryGenerateSegmentScaledTag:       draw.GenerateSegmentScaledTag,
	entryGenerateSegmentScaledWrite:     draw.GenerateSegmentScaledWrite,
	entryGenerateSegmentScaledFlatTag:   draw.GenerateSegmentScaledFlatTag,
	entryGenerateSegmentScaledFlatWrite: draw.GenerateSegmentScaledFlatWrite,
	entryGenerateErase:                  draw.GenerateErase,
}

// generateFuncByName is the function of the generate entry point
// named name, and whether name is one.
func generateFuncByName(name string) (generateFunc, bool) {
	for e, fn := range generateFuncs {
		if entryNames[e] == name {
			return fn, true
		}
	}
	return nil, false
}

// generatePass runs thread t of n of the pass, tag (0) or write (1),
// over op through the entry point the renderer dispatches op's class
// with (generateEntry).
func generatePass(b *draw.Buffers, op *draw.DrawOp, pass int, t, n, g uint32) {
	generateFuncs[generateEntry(opClass(op), pass)](b, op, t, n, g)
}

// vdp1GenerateMatch runs the passes and the resolve over the input's
// entries and holds the frame buffer equal to the walk's.
func vdp1GenerateMatch(t *testing.T, in vdp1GenerateInput) {
	t.Helper()
	fb := compute.VDP1FB(append([]byte(nil), in.pre...))
	b := draw.Buffers{VRAM: (*compute.VDP1VRAM)(in.v.vram), FB: fb, Round: newRoundState(), Records: in.v.lineRecords}
	const n = 7
	for i := range in.ops {
		for th := n - 1; th >= 0; th-- {
			generatePass(&b, &in.ops[i], 0, uint32(th), n, uint32(i))
		}
	}
	for i := range in.ops {
		for th := range uint32(n) {
			generatePass(&b, &in.ops[i], 1, th, n, uint32(i))
		}
	}
	for i := range uint32(compute.VDP1FBSize / 2) {
		draw.Resolve(fb, b.Round, i)
	}
	if !bytes.Equal(fb[:], in.v.drawFB) {
		t.Fatalf("the passes differ from the walk at byte %d", firstDiff(fb[:], in.v.drawFB))
	}
}

// vdp1Device is the platform's device with the generate pipelines and
// the buffers of one scene, its ops held as the renderer holds them:
// in rounds split at each erase (vdp1Round), in list order.
type vdp1Device struct {
	prog  *hostgpu.Program
	pipes map[int]hostgpu.Pipeline // by generate entry constant
	bufs  []hostgpu.Buffer

	vram, rec, opBuf    hostgpu.Buffer    // upload buffers the passes read
	pre                 hostgpu.Buffer    // the frame buffer's pre-draw contents, which reset copies in
	fb                  hostgpu.Buffer    // working buffers the passes write
	stamps, heads, pool hostgpu.Buffer    // the round state, in field order
	wideNone            [4]hostgpu.Buffer // one-word buffers bound in place of expanded color's, which no scene uses
	rounds              []vdp1Round
}

// vdp1Round is a run of a scene's ops: an erase alone, at slot erase,
// or the keyed ops between two erases, by class, class c at slots
// classes[c] (erase -1).
type vdp1Round struct {
	erase   int
	classes [gpuOpClasses][2]int
}

// openVDP1Device builds the compute sources on the platform's default
// backend, skipping the test where there is none, and resolves the
// generate pipelines.
func openVDP1Device(tb testing.TB) *vdp1Device {
	tb.Helper()
	parent, subs := ComputeSources()
	prog, err := backend.Open(defaultBackend(), nil, parent, subs...)
	if err != nil {
		tb.Skip(err)
	}
	tb.Logf("device %s", prog.Device.Name())
	d := &vdp1Device{prog: prog, pipes: make(map[int]hostgpu.Pipeline)}
	tb.Cleanup(func() {
		d.release()
		prog.Device.Close()
	})
	for e := range generateFuncs {
		if d.pipes[e], err = prog.Pipeline(entryNames[e]); err != nil {
			tb.Fatal(err)
		}
	}
	return d
}

// release frees the scene's buffers.
func (d *vdp1Device) release() {
	for _, b := range d.bufs {
		b.Release()
	}
	d.bufs = nil
}

// load allocates the scene's buffers and uploads what does not
// change between runs: the VRAM, the line records, the ops, and the
// frame buffer's pre-draw contents.
func (d *vdp1Device) load(tb testing.TB, in vdp1GenerateInput) {
	tb.Helper()
	d.release()
	buffer := func(size int, kind hostgpu.BufferKind) hostgpu.Buffer {
		b, err := d.prog.Device.NewBuffer(size, kind)
		if err != nil {
			tb.Fatal(err)
		}
		d.bufs = append(d.bufs, b)
		return b
	}
	opSize := int(unsafe.Sizeof(draw.DrawOp{}))
	d.vram = buffer(compute.VDP1VRAMSize, hostgpu.BufferUpload)
	d.pre = buffer(compute.VDP1FBSize, hostgpu.BufferUpload)
	d.fb = buffer(compute.VDP1FBSize, hostgpu.BufferWorking)
	s := bufferSizes(0, 0, 0, 0, compute.VDP1FBSize, 1, 1, false)
	d.stamps = buffer(s.stamps*4, hostgpu.BufferWorking)
	d.heads = buffer(s.heads*4, hostgpu.BufferWorking)
	d.pool = buffer(s.pool*4, hostgpu.BufferWorking)
	d.rec = buffer(len(in.v.lineRecords)*4, hostgpu.BufferUpload)
	d.opBuf = buffer(max(len(in.ops), 1)*opSize, hostgpu.BufferUpload)
	for i := range d.wideNone {
		d.wideNone[i] = buffer(4, hostgpu.BufferWorking)
	}
	copy(d.vram.Bytes(), in.v.vram)
	copy(d.pre.Bytes(), in.pre)
	rec := in.v.lineRecords
	copy(d.rec.Bytes(), unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(rec))), int(in.v.recordWords)*4))
	ops := unsafe.Slice((*draw.DrawOp)(unsafe.Pointer(&d.opBuf.Bytes()[0])), len(in.ops))
	d.rounds = d.rounds[:0]
	slot := 0
	for from := 0; from < len(in.ops); {
		if opClass(&in.ops[from]) == gpuEraseClass {
			ops[slot] = in.ops[from]
			d.rounds = append(d.rounds, vdp1Round{erase: slot})
			slot++
			from++
			continue
		}
		to := from
		for to < len(in.ops) && opClass(&in.ops[to]) != gpuEraseClass {
			to++
		}
		r := vdp1Round{erase: -1}
		for c := range r.classes {
			r.classes[c][0] = slot
			for i := from; i < to; i++ {
				if opClass(&in.ops[i]) == c {
					ops[slot] = in.ops[i]
					slot++
				}
			}
			r.classes[c][1] = slot
		}
		d.rounds = append(d.rounds, r)
		from = to
	}
}

// reset puts the scene's frame buffer back to its pre-draw contents
// and clears the round state, in a submission waited for at once.
func (d *vdp1Device) reset(tb testing.TB) {
	tb.Helper()
	cmds, err := d.prog.Device.Begin()
	if err != nil {
		tb.Fatal(err)
	}
	cmds.Copy(d.fb, 0, d.pre, 0, compute.VDP1FBSize)
	for _, b := range []hostgpu.Buffer{d.stamps, d.heads, d.pool} {
		cmds.Fill(b, 0, b.Size(), 0)
	}
	if err := d.prog.Device.Wait(cmds.Commit()); err != nil {
		tb.Fatal(err)
	}
}

// draw encodes the scene's rounds in order, as the renderer does
// (encodeVDP1): an erase dispatched once on its own, and a round of
// keyed ops through the passes, a dispatch per class through the
// class's entry point (generateEntry), each op a group of threads
// across, the write pass when write is set, a barrier after each
// stage, and waits for the submission.
func (d *vdp1Device) draw(tb testing.TB, threads int, write bool) {
	tb.Helper()
	cmds, err := d.prog.Device.Begin()
	if err != nil {
		tb.Fatal(err)
	}
	// The generate entries' buffers in the renderer's binding order
	// (dispatchGenerate), expanded color's in their place as one word
	// each, as the renderer binds them while they are not allocated.
	bufs := []hostgpu.Buffer{d.vram, d.fb, d.stamps, d.heads, d.pool, d.rec, d.wideNone[0], d.wideNone[1], d.wideNone[2], d.wideNone[3], d.opBuf}
	opSize := uint32(unsafe.Sizeof(draw.DrawOp{}))
	dispatch := func(entry, first, n int) {
		rec := hostgpu.Dispatch{BoundX: uint32(threads), BoundY: uint32(n), ParamsOffset: uint32(first) * opSize, ParamsStride: opSize}
		cmds.Dispatch(d.pipes[entry], bufs, rec, [2]int{threads, n})
	}
	for _, r := range d.rounds {
		if r.erase >= 0 {
			dispatch(entryGenerateErase, r.erase, 1)
			cmds.Barrier()
			continue
		}
		for p := range 2 {
			if p == 1 && !write {
				break
			}
			for c, s := range r.classes {
				if s[1] > s[0] {
					dispatch(generateEntry(c, p), s[0], s[1]-s[0])
				}
			}
			cmds.Barrier()
		}
	}
	if err := d.prog.Device.Wait(cmds.Commit()); err != nil {
		tb.Fatal(err)
	}
}

// check holds the device frame buffer equal to the walk's for a
// replace-class scene.
func (d *vdp1Device) check(tb testing.TB, in vdp1GenerateInput) {
	tb.Helper()
	if !replaceClass(in.ops) {
		return
	}
	if got, want := devicetest.ReadBack(tb, d.prog.Device, d.fb), in.v.drawFB; !bytes.Equal(got, want) {
		tb.Fatalf("%s: the device passes differ from the walk at byte %d: %s", in.name, firstDiff(got, want), bytesAround(firstDiff(got, want), got, want, in.pre))
	}
}

// bytesAround shows eight bytes from i of the device buffer, the
// reference, and the pre-draw buffer, so a failure tells a store
// that never landed from one that landed with the wrong value.
func bytesAround(i int, got, want, pre []byte) string {
	window := func(b []byte) []byte {
		return b[i:min(i+8, len(b))]
	}
	return fmt.Sprintf("device % x, want % x, before the draw % x", window(got), window(want), window(pre))
}

// vdp1TagPass runs the tag pass alone over the input's entries as Go
// loops with a group of seven threads and returns the frame buffer
// and the order stamps it leaves: an erase writes the frame buffer
// in the tag pass, every other op raises stamps.
func vdp1TagPass(in vdp1GenerateInput) ([]byte, compute.OrderStamps) {
	fb := compute.VDP1FB(append([]byte(nil), in.pre...))
	b := draw.Buffers{VRAM: (*compute.VDP1VRAM)(in.v.vram), FB: fb, Round: newRoundState(), Records: in.v.lineRecords}
	const n = 7
	for i := range in.ops {
		for th := range uint32(n) {
			generatePass(&b, &in.ops[i], 0, th, n, uint32(i))
		}
	}
	return fb, b.Round.Stamps
}

// checkTag holds the device's frame buffer and order stamps after the
// tag pass alone equal to the Go tag pass's for a replace-class
// scene. A stamp difference reports how many stamps each side raised,
// which tells a pass that never stored from one that stored wrongly.
func (d *vdp1Device) checkTag(tb testing.TB, in vdp1GenerateInput, fb []byte, stamps compute.OrderStamps) {
	tb.Helper()
	if !replaceClass(in.ops) {
		return
	}
	if got := devicetest.ReadBack(tb, d.prog.Device, d.fb); !bytes.Equal(got, fb) {
		tb.Fatalf("%s: the device tag pass differs from the Go tag pass at frame buffer byte %d: %s", in.name, firstDiff(got, fb), bytesAround(firstDiff(got, fb), got, fb, in.pre))
	}
	stampBytes := devicetest.ReadBack(tb, d.prog.Device, d.stamps)
	got := unsafe.Slice((*uint32)(unsafe.Pointer(&stampBytes[0])), len(stampBytes)/4)
	for i := range stamps {
		if got[i] != stamps[i] {
			tb.Fatalf("%s: the device tag pass differs from the Go tag pass at stamp %d: device %08x go %08x (device raised %d stamps, go %d)", in.name, i, got[i], stamps[i], countNonzero(got), countNonzero(stamps))
		}
	}
}

// countNonzero is the number of nonzero words.
func countNonzero(words []uint32) int {
	n := 0
	for _, w := range words {
		if w != 0 {
			n++
		}
	}
	return n
}

// TestGPUVDP1Generate runs the passes on the device over every
// benchmark scene at each thread count: the tag pass alone, held
// equal to the Go tag pass, then both passes, held equal to the
// walk, for the replace-class scenes.
func TestGPUVDP1Generate(t *testing.T) {
	d := openVDP1Device(t)
	for _, s := range vdp1GenerateScenes() {
		in := vdp1GenerateScene(s)
		if len(in.ops) == 0 {
			continue
		}
		d.load(t, in)
		tagFB, tagStamps := vdp1TagPass(in)
		for _, threads := range vdp1GenerateThreads {
			t.Run(fmt.Sprintf("%s/%d", s.name, threads), func(t *testing.T) {
				d.reset(t)
				d.draw(t, threads, false)
				d.checkTag(t, in, tagFB, tagStamps)
				d.reset(t)
				d.draw(t, threads, true)
				d.check(t, in)
			})
		}
	}
}

// BenchmarkVDP1Generate measures the device's generation of each
// benchmark scene's ops: the tag pass alone and the tag pass with the
// write pass, at each thread count per op. ns/op is the submission
// of one scene's draw and its wait, comparable with BenchmarkVDP1's
// cost of the walk drawing the same scene. The frame buffer and the
// round state are reset outside the timed region, and the replace-class
// scenes are held equal to the walk after the timed loop.
func BenchmarkVDP1Generate(b *testing.B) {
	d := openVDP1Device(b)
	for _, s := range benchVDP1Scenes() {
		in := vdp1GenerateScene(s)
		if len(in.ops) == 0 {
			continue
		}
		d.load(b, in)
		for _, threads := range vdp1GenerateThreads {
			for _, form := range []struct {
				name  string
				write bool
			}{{"tag", false}, {"tag+write", true}} {
				b.Run(fmt.Sprintf("%s/%d/%s", s.name, threads, form.name), func(b *testing.B) {
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						d.reset(b)
						b.StartTimer()
						d.draw(b, threads, form.write)
					}
					b.StopTimer()
					if form.write {
						d.check(b, in)
					}
				})
			}
		}
	}
}
