// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/core/compute/screen"
	"github.com/user-none/erings/internal/hostgpu"
)

// expandedColorConfig is cfg with expanded color on.
func expandedColorConfig(cfg enhanceConfig) enhanceConfig {
	cfg.expandRange, cfg.wideVDP1 = true, true
	return cfg
}

// sceneHasColorCalc reports whether the scene's list holds an entry
// wideOp accepts with expanded color on: a drawing entry with color
// calculation, which the walk leaves only in 16-bit frame buffers
// without MSB-on.
func sceneHasColorCalc(s benchVDP1Scene) bool {
	v := s.build()
	benchVDP1Change(v)
	for line := 0; line < vdp1DriveScanlines; line++ {
		v.TickSystemCycles(benchVDP1WalkerTick)
	}
	cfg := expandedColorConfig(enhanceConfig{})
	for i := range v.ops {
		if wideOp(cfg, &v.ops[i]) {
			return true
		}
	}
	return false
}

// wideConfigs are the configurations the activation tests drive at
// each scale shift: expanded color alone and with mesh transparency.
func wideConfigs(shift uint32) []enhanceConfig {
	return []enhanceConfig{
		expandedColorConfig(enhanceConfig{shift: shift}),
		expandedColorConfig(enhanceConfig{shift: shift, meshVDP1: true, meshVDP2: true}),
	}
}

// TestWideActivationSoftware drives every mesh scene through the
// enhanced software renderer with expanded color on, alone and with
// mesh transparency, at scale shifts 0 and 1: a scene with a color
// calculation entry activates expanded color and allocates both
// halves' planes, a word per 16-bit pixel of the pair, the doubled
// pair's when a mesh activated too, and erase counts of a word per
// erase group; a scene without one allocates none.
func TestWideActivationSoftware(t *testing.T) {
	ccScenes := 0
	for _, s := range meshScenes(t) {
		if sceneHasColorCalc(s) {
			ccScenes++
		}
	}
	if ccScenes < 3 {
		t.Fatalf("%d scenes with a color calculation entry", ccScenes)
	}
	for _, s := range meshScenes(t) {
		cc := sceneHasColorCalc(s)
		for shift := uint32(0); shift <= 1; shift++ {
			for _, cfg := range wideConfigs(shift) {
				t.Run(fmt.Sprintf("%s shift %d mesh %v", s.name, shift, cfg.meshVDP1), func(t *testing.T) {
					e, _ := enhancedVDP1DriveConfig(t, s, cfg)
					defer e.close()
					if e.vdp2.enhance.wideActive != cc {
						t.Fatalf("wideActive %v for a scene with color calculation %v", e.vdp2.enhance.wideActive, cc)
					}
					for h := range e.vdp1FB {
						if !cc {
							if e.wideColors[h] != nil || e.wideTags[h] != nil || e.wideCounts[h] != nil {
								t.Fatalf("half %d has planes without an activation", h)
							}
							continue
						}
						if got, want := len(e.wideColors[h]), len(e.vdp1FB[h])/2; got != want || len(e.wideTags[h]) != want {
							t.Fatalf("half %d planes of %d and %d words, want %d", h, got, len(e.wideTags[h]), want)
						}
						if got, want := len(e.wideCounts[h]), compute.VDP1FBSize/draw.EraseGroupBytes*e.vdp2.rowFactor(); got != want {
							t.Fatalf("half %d erase counts of %d words, want %d", h, got, want)
						}
					}
				})
			}
		}
	}
}

// TestWidePairMatchesOff holds the pair the enhanced software renderer
// draws with expanded color on to the pair it draws with the option
// off, alone and with mesh transparency: the main samples are stored
// as without the option.
func TestWidePairMatchesOff(t *testing.T) {
	for _, s := range meshScenes(t) {
		for shift := uint32(0); shift <= 1; shift++ {
			for _, cfg := range wideConfigs(shift) {
				t.Run(fmt.Sprintf("%s shift %d mesh %v", s.name, shift, cfg.meshVDP1), func(t *testing.T) {
					off := cfg
					off.expandRange, off.wideVDP1 = false, false
					want, _ := enhancedVDP1DriveConfig(t, s, off)
					defer want.close()
					got, _ := enhancedVDP1DriveConfig(t, s, cfg)
					defer got.close()
					for h := range got.vdp1FB {
						if !bytes.Equal(got.vdp1FB[h], want.vdp1FB[h]) {
							t.Fatalf("half %d differs from the option off at byte %d", h, firstDiff(got.vdp1FB[h], want.vdp1FB[h]))
						}
					}
				})
			}
		}
	}
}

// TestExecWideActivationGPUMatchesSoftware drives every mesh scene
// through the enhanced GPU renderer on the executing device and the
// enhanced software renderer with expanded color on, alone and with
// mesh transparency, at scale shifts 0 and 1, and holds the device pair
// and the frame to the software renderer's: a scene with a color
// calculation entry allocates the device planes at the pair's words
// and the erase counts, a scene without one allocates none, and no
// fill, plane copy, or retired buffer is left pending after the frames.
func TestExecWideActivationGPUMatchesSoftware(t *testing.T) {
	parent, subs := ComputeSources()
	for _, s := range meshScenes(t) {
		cc := sceneHasColorCalc(s)
		for shift := uint32(0); shift <= 1; shift++ {
			for _, cfg := range wideConfigs(shift) {
				t.Run(fmt.Sprintf("%s shift %d mesh %v", s.name, shift, cfg.meshVDP1), func(t *testing.T) {
					var g *enhancedGPURenderer
					enhancedGPUVDP1MatchesConfig(t, s, cfg, func(v2 *VDP2, v1 *VDP1) (*enhancedGPURenderer, error) {
						prog, err := hostgpu.Build(&execDevice{}, nil, parent, subs...)
						if err != nil {
							t.Fatal(err)
						}
						g, err = newEnhancedGPURenderer(v2, v1, prog, gpuBatchLines>>shift)
						return g, err
					})
					for h := range g.vdp1FB {
						if !cc {
							if g.wideColors[h] != nil || g.wideTags[h] != nil || g.wideCounts[h] != nil {
								t.Fatalf("half %d has device planes without an activation", h)
							}
							continue
						}
						if got, want := g.wideColors[h].Size(), 2*g.vdp1FB[h].Size(); got != want || g.wideTags[h].Size() != want {
							t.Fatalf("half %d device planes of %d and %d bytes, want %d", h, got, g.wideTags[h].Size(), want)
						}
						if got, want := g.wideCounts[h].Size(), 4*compute.VDP1FBSize/draw.EraseGroupBytes*g.vdp2.rowFactor(); got != want {
							t.Fatalf("half %d device erase counts of %d bytes, want %d", h, got, want)
						}
					}
					if len(g.wideFill) != 0 || g.wideFrom[0][0] != nil {
						t.Fatal("a plane fill or copy is still pending after the frames")
					}
					for i := range g.staging {
						if n := len(g.staging[i].retired); n != 0 {
							t.Fatalf("region %d still holds %d retired buffers after the frames", i, n)
						}
					}
				})
			}
		}
	}
}

// mixedSpriteVDP2 is spriteVDP2 with the sprite layer in the mixed
// mode, so its MSB-set pixels are RGB and take their 8-bit colors.
func mixedSpriteVDP2() *VDP2 {
	v := spriteVDP2()
	benchReg(v, vdp2SPCTL, 0x0020)
	return v
}

// TestExecWideCompositeMatchesSoftware drives every mesh scene with a
// color calculation entry over a mixed-mode sprite layer through the
// enhanced GPU renderer on the executing device and the enhanced
// software renderer with expanded color on, alone and with mesh
// transparency, at scale shifts 0 and 1, and holds the pair, the 8-bit
// colors, and the frame to the software renderer's: the composite and
// the second composite read the display half's planes, the second
// composite's at the side samples.
func TestExecWideCompositeMatchesSoftware(t *testing.T) {
	parent, subs := ComputeSources()
	for _, s := range meshScenes(t) {
		if !sceneHasColorCalc(s) {
			continue
		}
		for shift := uint32(0); shift <= 1; shift++ {
			for _, cfg := range wideConfigs(shift) {
				t.Run(fmt.Sprintf("%s shift %d mesh %v", s.name, shift, cfg.meshVDP1), func(t *testing.T) {
					enhancedGPUVDP1MatchesWith(t, s, cfg, mixedSpriteVDP2, func(v2 *VDP2, v1 *VDP1) (*enhancedGPURenderer, error) {
						prog, err := hostgpu.Build(&execDevice{}, nil, parent, subs...)
						if err != nil {
							t.Fatal(err)
						}
						return newEnhancedGPURenderer(v2, v1, prog, gpuBatchLines>>shift)
					})
				})
			}
		}
	}
}

// TestWideCompositeChangesFrame holds the composite's plane reads to a
// visible effect: a scene with a color calculation entry over a
// mixed-mode sprite layer renders a frame with expanded color on that
// differs from the frame of the range expansion alone.
func TestWideCompositeChangesFrame(t *testing.T) {
	var s benchVDP1Scene
	for _, c := range benchVDP1Scenes() {
		if c.name == "normal sprite RGB gouraud" {
			s = c
		}
	}
	cfg := expandedColorConfig(enhanceConfig{})
	rangeOnly := cfg
	rangeOnly.wideVDP1 = false
	want, _ := enhancedVDP1DriveWith(t, s, rangeOnly, mixedSpriteVDP2)
	defer want.close()
	got, _ := enhancedVDP1DriveWith(t, s, cfg, mixedSpriteVDP2)
	defer got.close()
	if bytes.Equal(got.framebuffer(), want.framebuffer()) {
		t.Fatal("the 8-bit colors did not reach the frame")
	}
}

// TestWideActiveRendererOpensWithPlanes holds a renderer opened once
// expanded color has activated to its sizes, in both enhanced
// renderers: planes and erase counts allocated at open, and none once
// turning the option off has cleared the activation.
func TestWideActiveRendererOpensWithPlanes(t *testing.T) {
	cfg := expandedColorConfig(enhanceConfig{shift: 1})
	v1, v2 := benchVDP1Scenes()[0].build(), spriteVDP2()
	v2.setEnhance(cfg)
	v2.enhance.wideActive = true
	e := newEnhancedRenderer(v2, v1)
	for h := range e.vdp1FB {
		if len(e.wideColors[h]) != len(e.vdp1FB[h])/2 || len(e.wideCounts[h]) != compute.VDP1FBSize/draw.EraseGroupBytes {
			t.Fatalf("software half %d opened with planes of %d words and counts of %d", h, len(e.wideColors[h]), len(e.wideCounts[h]))
		}
	}
	e.close()

	parent, subs := ComputeSources()
	prog, err := hostgpu.Build(&execDevice{}, nil, parent, subs...)
	if err != nil {
		t.Fatal(err)
	}
	g, err := newEnhancedGPURenderer(v2, v1, prog, gpuBatchLines)
	if err != nil {
		t.Fatal(err)
	}
	for h := range g.vdp1FB {
		if g.wideColors[h] == nil || g.wideColors[h].Size() != 2*g.vdp1FB[h].Size() {
			t.Fatalf("device half %d opened without planes at the pair's words", h)
		}
	}
	pending := map[hostgpu.Buffer]bool{}
	for _, b := range g.wideFill {
		pending[b] = true
	}
	opened := []hostgpu.Buffer{g.wideFrags}
	for h := range g.wideColors {
		opened = append(opened, g.wideColors[h], g.wideTags[h], g.wideCounts[h])
	}
	for i, b := range opened {
		if b == nil || !pending[b] {
			t.Fatalf("expanded color buffer %d not allocated and pending its zero fill at open", i)
		}
	}
	g.close()

	v2.setEnhance(enhanceConfig{shift: 1})
	if v2.enhance.wideActive {
		t.Fatal("turning expanded color off kept the activation")
	}
	e = newEnhancedRenderer(v2, v1)
	defer e.close()
	for h := range e.wideColors {
		if e.wideColors[h] != nil || e.wideCounts[h] != nil {
			t.Fatalf("software half %d opened with planes after the option was turned off", h)
		}
	}
}

// TestWideAgreement holds the draw package's copies of expanded color's
// shared rules to the screen package's: the range expansion of all
// 32768 colors, the erase group of every native position of each frame
// buffer layout, and the tag comparison over pixels, counts past 2^16,
// and tags off by a bit of either.
func TestWideAgreement(t *testing.T) {
	for v := uint32(0); v < 0x8000; v++ {
		if got, want := draw.ExpandPixel(v|0x8000), screen.ExpandColor(screen.RGB555To888(v)); got != want {
			t.Fatalf("color %#04x: draw %#06x, screen %#06x", v, got, want)
		}
	}
	for _, l := range []struct{ width, height, bytes uint32 }{{512, 256, 2}, {1024, 256, 1}, {512, 512, 1}, {512, 512, 2}} {
		for row := range l.height {
			for col := range l.width {
				if got, want := draw.EraseGroup(row, col, l.width, l.bytes), screen.EraseGroup(row, col, l.width, l.bytes); got != want {
					t.Fatalf("layout %+v (%d, %d): draw group %d, screen %d", l, col, row, got, want)
				}
			}
		}
	}
	for _, pixel := range []uint32{0x8000, 0x8001, 0xFFFF, 0x7FFF, 0} {
		for _, count := range []uint32{0, 1, 0xFFFF, 1 << 16, 1<<16 + 3} {
			tag := pixel | count<<16
			for _, t2 := range []uint32{tag, tag ^ 1, tag ^ 1<<16, 0} {
				if draw.WideTagMatches(t2, pixel, count) != screen.WideTagMatches(t2, pixel, count) {
					t.Fatalf("tag %#08x pixel %#04x count %d: the comparisons disagree", t2, pixel, count)
				}
			}
		}
	}
}

// wideCompositeFrame renders one frame of a sprite layer over the
// pixels px (by native position) of a 16-bit frame buffer through the
// enhanced software renderer at native scale with expanded color
// active, SPCTL spctl and TVMD tvmd (0 for the default), after set has
// written the half's planes and erase counts, and returns the output
// dot at each position of at.
func wideCompositeFrame(t *testing.T, spctl, tvmd uint16, px map[[2]int]uint16, set func(e *enhancedRenderer, h uint32), at [][2]int) []uint32 {
	t.Helper()
	v := spriteVDP2()
	benchReg(v, vdp2SPCTL, spctl)
	if tvmd != 0 {
		benchReg(v, vdp2TVMD, tvmd)
	}
	v1 := NewVDP1(NewSCU())
	for p, val := range px {
		v1.WriteFB16(uint32((p[1]*512+p[0])*2), val)
	}
	v1.VBlankIn()
	fb := benchFBView(v1)
	v.setEnhance(expandedColorConfig(enhanceConfig{}))
	v.enhance.wideActive = true
	e := newEnhancedRenderer(v, v1)
	defer e.close()
	e.vdp1Line(1)
	set(e, v1.physicalBuffer(fb.data))
	renderFrame(v, e, fb, nil)
	stride := e.framebufferStride() / 4
	out := make([]uint32, len(at))
	for k, p := range at {
		out[k] = e.outputFramebuffer[p[1]*stride+p[0]] & 0xFFFFFF
	}
	return out
}

// TestWideCompositeReads holds the composite's read of a mixed-mode RGB
// sprite pixel to its plane: the 8-bit color where the tag matches the
// pixel and its group's count, and the pixel expanded with a stale
// pixel, a stale group count, or a zero tag. A pixel next to a group a
// partial erase advanced keeps its color. A palette pixel and a
// sprite type that is not mixed ignore the planes.
func TestWideCompositeReads(t *testing.T) {
	const rgb = 0x8000 | 9<<10 | 17<<5 | 3
	const color = 0x123456
	pos := [][2]int{{20, 10}, {21, 10}, {22, 10}, {23, 10}, {31, 12}, {32, 12}}
	px := map[[2]int]uint16{}
	for _, p := range pos {
		px[p] = rgb
	}
	set := func(e *enhancedRenderer, h uint32) {
		word := func(p [2]int) int { return p[1]*512 + p[0] }
		tag := func(pixel uint32, count uint32) uint32 { return pixel | count<<16 }
		for _, p := range pos {
			e.wideColors[h][word(p)] = color
			e.wideTags[h][word(p)] = tag(rgb, 0)
		}
		e.wideTags[h][word(pos[1])] = tag(rgb^1, 0)
		e.wideTags[h][word(pos[2])] = tag(rgb, 1)
		e.wideTags[h][word(pos[3])] = 0
		// The group of native (32, 12), columns 32 to 39 of row 12.
		e.wideCounts[h][draw.EraseGroup(12, 32, 512, 2)]++
	}
	expanded := draw.ExpandPixel(rgb)
	got := wideCompositeFrame(t, 0x0020, 0, px, set, pos)
	want := []uint32{color, expanded, expanded, expanded, color, expanded}
	for k := range want {
		if got[k] != want[k] {
			t.Fatalf("mixed mode, position %v: %#06x, want %#06x", pos[k], got[k], want[k])
		}
	}

	// The same pixels as palette pixels, and as type 0 pixels without
	// the mixed mode: the plane, though valid by its tag, is not read.
	pal := map[[2]int]uint16{pos[0]: 0x0021}
	palSet := func(e *enhancedRenderer, h uint32) {
		w := pos[0][1]*512 + pos[0][0]
		e.wideColors[h][w], e.wideTags[h][w] = color, 0x0021
	}
	if got := wideCompositeFrame(t, 0x0020, 0, pal, palSet, pos[:1]); got[0] == color {
		t.Fatal("a palette pixel read the plane")
	}
	if got := wideCompositeFrame(t, 0x0000, 0, px, set, pos[:1]); got[0] == color {
		t.Fatal("a sprite type without the mixed mode read the plane")
	}
}

// TestWideCompositeHiRes holds the composite's plane read under the
// hi-res halving, a 640-dot screen over the 512-wide 16-bit frame
// buffer: both dots a pixel covers read its 8-bit color where its tag
// is valid, and both read the pixel expanded where its tag is stale.
func TestWideCompositeHiRes(t *testing.T) {
	const rgb = 0x8000 | 9<<10 | 17<<5 | 3
	const color = 0x123456
	valid, stale := [2]int{20, 10}, [2]int{21, 10}
	px := map[[2]int]uint16{valid: rgb, stale: rgb}
	set := func(e *enhancedRenderer, h uint32) {
		for _, p := range [][2]int{valid, stale} {
			w := p[1]*512 + p[0]
			e.wideColors[h][w] = color
			e.wideTags[h][w] = rgb
		}
		e.wideTags[h][stale[1]*512+stale[0]] = rgb ^ 1
	}
	at := [][2]int{{40, 10}, {41, 10}, {42, 10}, {43, 10}}
	got := wideCompositeFrame(t, 0x0020, 0x8002, px, set, at)
	expanded := draw.ExpandPixel(rgb)
	want := []uint32{color, color, expanded, expanded}
	for k := range want {
		if got[k] != want[k] {
			t.Fatalf("hi-res dot %v: %#06x, want %#06x", at[k], got[k], want[k])
		}
	}
}

// eraseOp is a native erase of the rectangle (x0, y0)-(x1, y1) in a
// frame buffer of width by height pixels.
func eraseOp(x0, y0, x1, y1, width, height int32, is8bpp bool) draw.DrawOp {
	op := draw.DrawOp{Kind: draw.OpErase, Color: 0x8421}
	op.Pixel.FBWidth, op.Pixel.FBHeight, op.Pixel.Is8bpp = width, height, is8bpp
	op.X[0], op.Y[0], op.X[2], op.Y[2] = x0, y0, x1, y1
	return op
}

// TestWideEraseCounts holds the erase count advance to the groups an
// erase covers: a full erase advances every group once, a partial
// erase only the groups its rectangle covers, whole groups of 16 bytes
// of a native line, in the 16-bit and the 8-bit modes, at scale shifts
// 0 and 1, and in a doubled half, whose erase covers both doubled rows
// of each row, and a 1-dot erase only its group.
func TestWideEraseCounts(t *testing.T) {
	cases := []struct {
		name               string
		op                 draw.DrawOp
		bytes              int32
		gx0, gx1, gy0, gy1 int32 // the groups and native rows covered, inclusive, in the half's native layout
	}{
		{"full 16-bit", eraseOp(0, 0, 511, 255, 512, 256, false), 2, 0, 63, 0, 255},
		{"partial 16-bit", eraseOp(8, 10, 23, 20, 512, 256, false), 2, 1, 2, 10, 20},
		{"partial 8-bit", eraseOp(16, 3, 47, 9, 1024, 256, true), 1, 1, 2, 3, 9},
		{"1-dot 16-bit", eraseOp(8, 5, 8, 5, 512, 256, false), 2, 1, 1, 5, 5},
		{"rotation 8-bit 8 dots", eraseOp(16, 7, 23, 7, 512, 512, true), 1, 1, 1, 7, 7},
	}
	for _, c := range cases {
		for shift := uint32(0); shift <= 1; shift++ {
			for _, doubled := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s shift %d doubled %v", c.name, shift, doubled), func(t *testing.T) {
					var op draw.DrawOp
					deriveOp(&op, &c.op, shift, fbHalfLayout{doubled: doubled}, false, false)
					rowFactor := int32(1)
					gy0, gy1 := c.gy0, c.gy1
					if doubled {
						rowFactor = 2
						gy0, gy1 = 2*gy0, 2*gy1+1
					}
					counts := make(compute.VDP1WideEraseCounts, compute.VDP1FBSize/draw.EraseGroupBytes*int(rowFactor))
					p, groups := wideEraseParams(&op)
					for i := range uint32(groups) {
						draw.AdvanceEraseCounts(counts, &p, i)
					}
					rowGroups := c.op.Pixel.FBWidth * c.bytes / draw.EraseGroupBytes
					for i, n := range counts {
						row, g := int32(i)/rowGroups, int32(i)%rowGroups
						want := uint32(0)
						if row >= gy0 && row <= gy1 && g >= c.gx0 && g <= c.gx1 {
							want = 1
						}
						if n != want {
							t.Fatalf("group %d of native row %d: count %d, want %d", g, row, n, want)
						}
					}
				})
			}
		}
	}
}
