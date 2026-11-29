// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"fmt"
	"testing"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/screen"
	"github.com/user-none/erings/internal/hostgpu"
)

// TestSetExpandedColor checks the expanded color option's selection:
// off keeps the accurate renderer, on at 1x selects the enhanced
// software renderer at native scale with both parts set, a request for
// the active state does not reopen the renderer, and turning the
// option off clears both parts and returns to the accurate renderer.
func TestSetExpandedColor(t *testing.T) {
	e := NewEmulator()
	defer e.Close()
	if _, ok := e.renderer.(*softwareRenderer); !ok {
		t.Fatalf("renderer with expanded color off is %T", e.renderer)
	}
	if err := e.SetExpandedColor(true); err != nil {
		t.Fatal(err)
	}
	r, ok := e.renderer.(*enhancedRenderer)
	if !ok || r.shift != 0 {
		t.Fatalf("renderer with expanded color on at 1x is %T", e.renderer)
	}
	if cfg := e.vdp2.enhance.cfg; !cfg.expandRange || !cfg.wideVDP1 {
		t.Fatalf("VDP2 configuration %+v, want both parts on", cfg)
	}
	if err := e.SetExpandedColor(true); err != nil {
		t.Fatal(err)
	}
	if e.renderer != r {
		t.Fatal("a request for the active state reopened the renderer")
	}
	e.SetOption("expanded_color", "false")
	if _, ok := e.renderer.(*softwareRenderer); !ok {
		t.Fatalf("renderer with expanded color off at 1x is %T", e.renderer)
	}
	if cfg := e.vdp2.enhance.cfg; cfg.expandRange || cfg.wideVDP1 {
		t.Fatalf("VDP2 still has expanded color: %+v", cfg)
	}
}

// TestPaletteChanges checks the VDP2's changed palette entries: one
// CRAM write gives its entry, writes to two distant entries give the
// range between them, a rebuild gives every entry of the mode, and a
// take empties the range.
func TestPaletteChanges(t *testing.T) {
	v := benchVDP2()
	v.buildCRAMCache()
	v.takePaletteChanges()
	if _, _, ok := v.takePaletteChanges(); ok {
		t.Fatal("range not empty after a take")
	}
	v.WriteCRAM16(5*2, 0x1234)
	if lo, hi, ok := v.takePaletteChanges(); !ok || lo != 5 || hi != 5 {
		t.Fatalf("one write: %d..%d %v, want 5..5", lo, hi, ok)
	}
	v.WriteCRAM16(900*2, 0x0042)
	v.WriteCRAM16(12*2, 0x0042)
	if lo, hi, ok := v.takePaletteChanges(); !ok || lo != 12 || hi != 900 {
		t.Fatalf("two writes: %d..%d %v, want 12..900", lo, hi, ok)
	}
	v.Write(vdp2RAMCTL*2, v.regs[vdp2RAMCTL])
	v.buildCRAMCache()
	if lo, hi, ok := v.takePaletteChanges(); !ok || lo != 0 || hi != 1023 {
		t.Fatalf("mode 0 rebuild: %d..%d %v, want 0..1023", lo, hi, ok)
	}
	if _, _, ok := v.takePaletteChanges(); ok {
		t.Fatal("range not empty after a take")
	}
}

// enhancedPaletteMatches checks the enhanced renderer's palette
// against the VDP2's cache for every entry of the cache's mode: the
// cache unexpanded, PaletteEntry's decode of CRAM, and the renderer's
// the cache's entry expanded in modes 0 and 1.
func enhancedPaletteMatches(t *testing.T, name string, e *enhancedRenderer) {
	t.Helper()
	v := e.vdp2
	cram := (*compute.CRAM)(v.cram)
	for i := uint32(0); i <= v.cramCacheMask; i++ {
		hw := screen.PaletteEntry(cram, &screen.PaletteParams{Mode: v.cramCacheMode}, i)
		if v.palette[i] != hw {
			t.Fatalf("%s: VDP2 cache entry %d %#08x, want %#08x", name, i, v.palette[i], hw)
		}
		want := hw
		if v.cramCacheMode <= 1 {
			want = screen.ExpandColor(hw)
		}
		if e.palette[i] != want {
			t.Fatalf("%s: renderer entry %d %#08x, want %#08x", name, i, e.palette[i], want)
		}
	}
}

// TestEnhancedPaletteFollowsCRAM checks the enhanced software
// renderer's own palette with expanded color on: built at open, it
// follows a CRAM write taken at the next row's render and a CRAM mode
// change rebuilt at the next row's setup, while the VDP2's cache stays
// unexpanded.
func TestEnhancedPaletteFollowsCRAM(t *testing.T) {
	v := benchVDP2()
	v.buildCRAMCache()
	v.setEnhance(enhanceConfig{expandRange: true, wideVDP1: true})
	e := newEnhancedRenderer(v, NewVDP1(NewSCU()))
	defer e.close()
	enhancedPaletteMatches(t, "open", e)
	v.BeginFrame()
	e.beginFrame()
	beginRow(v, e, 0, vdp1FBView{})
	v.WriteCRAM16(7*2, 0x8000|0x7C1F)
	e.renderLine(0)
	enhancedPaletteMatches(t, "CRAM write", e)
	v.EndLine()
	v.Write(vdp2RAMCTL*2, v.regs[vdp2RAMCTL]|0x1000)
	v.WriteCRAM16(1500*2, 0x03E0)
	beginRow(v, e, 1, vdp1FBView{})
	e.renderLine(1)
	if v.cramCacheMode != 1 {
		t.Fatalf("cache mode %d after the RAMCTL write, want 1", v.cramCacheMode)
	}
	enhancedPaletteMatches(t, "mode change", e)
}

// expandedScene is a frame for the expanded color relation test: a
// VDP2 and the VDP1 whose display buffer its sprite layer reads, nil
// for none.
type expandedScene struct {
	name  string
	build func() (*VDP2, *VDP1)
}

// expandedBackScreen points the back screen at the last word of VRAM
// and writes a color there, so transparent dots show a 5-bit color.
func expandedBackScreen(v *VDP2) {
	benchReg(v, vdp2BKTAU, 0x0003)
	benchReg(v, vdp2BKTAL, 0xFFFF)
	v.WriteVRAM16(0x7FFFE, 0x2D6B)
}

// expandedScenes are scenes whose output has no color calculation,
// offset, or shadow, so each output color is a decoded 5-bit color:
// RGB 32K NBG cell and bitmap rows, palette NBG rows, an RGB 32K and
// a palette RBG row, and a mixed-mode sprite layer of RGB and palette
// pixels, each over a back screen color.
func expandedScenes() []expandedScene {
	vdp2Only := func(layer func(*VDP2)) func() (*VDP2, *VDP1) {
		return func() (*VDP2, *VDP1) {
			v := benchVDP2()
			layer(v)
			expandedBackScreen(v)
			return v, nil
		}
	}
	scenes := []expandedScene{
		{name: "back screen", build: vdp2Only(func(*VDP2) {})},
		{name: "NBG0 cell 32K", build: vdp2Only(func(v *VDP2) { benchNBG0Cell32K(v, 1) })},
		{name: "NBG0 cell 4bpp", build: vdp2Only(func(v *VDP2) { benchNBG0Cell4(v, 1) })},
		{name: "NBG0 cell 8bpp", build: vdp2Only(func(v *VDP2) { benchNBG0Cell8(v, 1) })},
		{name: "RBG0 cell", build: vdp2Only(func(v *VDP2) { benchRBG0Cell(v, 1) })},
		{name: "RBG0 cell 32K", build: vdp2Only(func(v *VDP2) {
			benchRBG0Cell(v, 1)
			benchReg(v, vdp2CHCTLB, v.regs[vdp2CHCTLB]&^0x7000|0x3000)
		})},
		{name: "mixed-mode sprite", build: func() (*VDP2, *VDP1) {
			v := spriteVDP2()
			benchReg(v, vdp2SPCTL, 0x0020)
			expandedBackScreen(v)
			v1 := NewVDP1(NewSCU())
			for y := 0; y < 256; y++ {
				for x := 0; x < 512; x++ {
					if p := benchSpritePixel(x, y); p != 0 {
						v1.WriteFB16(uint32((y*512+x)*2), p)
					}
				}
			}
			v1.VBlankIn()
			return v, v1
		}},
	}
	for _, s := range benchVDP2Scenes() {
		if s.name == "NBG0 bitmap 32K" {
			build := s.build
			scenes = append(scenes, expandedScene{name: s.name, build: func() (*VDP2, *VDP1) {
				v, _ := build()
				expandedBackScreen(v)
				return v, nil
			}})
		}
	}
	return scenes
}

// expandedSceneFrame renders one frame of the scene through the
// enhanced software renderer at native scale with cfg and returns its
// output.
func expandedSceneFrame(s expandedScene, cfg enhanceConfig) []uint32 {
	v, v1 := s.build()
	fb := vdp1FBView{}
	if v1 != nil {
		fb = benchFBView(v1)
	} else {
		v1 = NewVDP1(NewSCU())
	}
	v.setEnhance(cfg)
	e := newEnhancedRenderer(v, v1)
	defer e.close()
	e.vdp1Line(1)
	renderFrame(v, e, fb, nil)
	return append([]uint32(nil), e.outputFramebuffer...)
}

// TestExpandedColorScenes checks the range expansion over the 5-bit
// sources: with expanded color on, every output dot of a scene without
// color calculation is the dot of the same scene with the option off,
// expanded, and the scene has dots the expansion changes.
func TestExpandedColorScenes(t *testing.T) {
	for _, s := range expandedScenes() {
		t.Run(s.name, func(t *testing.T) {
			want := expandedSceneFrame(s, enhanceConfig{deinterlace: true})
			got := expandedSceneFrame(s, enhanceConfig{deinterlace: true, expandRange: true, wideVDP1: true})
			if len(got) != len(want) {
				t.Fatalf("output %d dots, want %d", len(got), len(want))
			}
			changed := 0
			for i := range want {
				w := want[i]&0xFF000000 | screen.ExpandColor(want[i]&screen.ColorMask)
				if got[i] != w {
					t.Fatalf("dot %d: %#08x, want %#08x (option off %#08x)", i, got[i], w, want[i])
				}
				if got[i] != want[i] {
					changed++
				}
			}
			if changed == 0 {
				t.Fatal("no dot changed")
			}
			colors := map[uint32]bool{}
			for _, c := range want {
				colors[c] = true
			}
			if s.name != "back screen" && len(colors) < 8 {
				t.Fatalf("%d colors: the scene's layer did not render", len(colors))
			}
		})
	}
}

// openEnhancedRendererConfig opens the enhanced software renderer on v
// at the enhancement configuration cfg.
func openEnhancedRendererConfig(cfg enhanceConfig) func(v *VDP2) frameRenderer {
	return func(v *VDP2) frameRenderer {
		v.setEnhance(cfg)
		return newEnhancedRenderer(v, NewVDP1(NewSCU()))
	}
}

// TestExecEnhancedGPUExpandedColorMatchesEnhancedSoftware is
// TestExecEnhancedGPUMatchesEnhancedSoftware with expanded color on:
// the GPU renderer's palette, built from its device CRAM, and its rows
// against the enhanced software renderer's palette, which follows the
// VDP2's changed entries, through the equivalenceFrames' mid-frame
// CRAM and RAMCTL writes.
func TestExecEnhancedGPUExpandedColorMatchesEnhancedSoftware(t *testing.T) {
	parent, subs := ComputeSources()
	for shift := uint32(0); shift <= 2; shift++ {
		cfg := enhanceConfig{shift: shift, expandRange: true, wideVDP1: true}
		for _, rows := range []int{1, gpuBatchLines >> shift, rowRecordMax} {
			for _, s := range enhancedScenes() {
				t.Run(fmt.Sprintf("%s shift %d batch %d", s.name, shift, rows), func(t *testing.T) {
					gpuMatchesSoftware(t, s, func(v *VDP2, v1 *VDP1) (*enhancedGPURenderer, error) {
						prog, err := hostgpu.Build(&execDevice{}, nil, parent, subs...)
						if err != nil {
							return nil, err
						}
						v.setEnhance(cfg)
						return newEnhancedGPURenderer(v, v1, prog, rows)
					}, openEnhancedRendererConfig(cfg))
				})
			}
		}
	}
}
