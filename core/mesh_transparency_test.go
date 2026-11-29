// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/core/compute/screen"
	"github.com/user-none/erings/internal/hostgpu"
)

// TestSetMeshTransparency checks the mesh transparency option's
// selection: on at 1x selects the enhanced software renderer at native
// scale, off returns to the accurate renderer, a request for the active
// state does not reopen the renderer, the VDP2 carries the
// configuration with both parts on, and turning the option off clears
// both and the activation so the next renderer opens at the single
// sizes.
func TestSetMeshTransparency(t *testing.T) {
	e := NewEmulator()
	defer e.Close()
	if err := e.SetMeshTransparency(true); err != nil {
		t.Fatal(err)
	}
	r, ok := e.renderer.(*enhancedRenderer)
	if !ok || r.shift != 0 {
		t.Fatalf("renderer with mesh transparency on at 1x is %T", e.renderer)
	}
	if cfg := e.vdp2.enhance.cfg; !cfg.meshVDP1 || !cfg.meshVDP2 {
		t.Fatalf("VDP2 configuration %+v, want both parts on", cfg)
	}
	if err := e.SetMeshTransparency(true); err != nil {
		t.Fatal(err)
	}
	if e.renderer != r {
		t.Fatal("a request for the active state reopened the renderer")
	}
	e.vdp2.enhance.meshActive = true
	e.SetOption("mesh_transparency", "false")
	if _, ok := e.renderer.(*softwareRenderer); !ok {
		t.Fatalf("renderer with mesh transparency off at 1x is %T", e.renderer)
	}
	if e.vdp2.enhance.cfg.mesh() || e.vdp2.enhance.meshActive {
		t.Fatalf("VDP2 still has mesh transparency: %+v", e.vdp2.enhance)
	}
}

// meshOverSpritesScene is a grid of normal sprites, then a grid of mesh
// normal sprites over them, so the activation comes after entries drawn
// into the pair it replaces.
func meshOverSpritesScene() benchVDP1Scene {
	return benchVDP1Scene{name: "mesh sprites over sprites", build: func() *VDP1 {
		v, l := benchVDP1()
		benchGrid(l, 8, 5, 30, 34, benchNormal8)
		benchGrid(l, 8, 5, 30, 34, func(x, y int16) benchCmd {
			c := benchNormal8(x+11, y+9)
			c.pmod |= 0x0100
			return c
		})
		l.end()
		return v
	}}
}

// meshScenes are the scenes the mesh transparency tests drive: every
// enhanced VDP1 scene, the mesh sprites among them, mesh sprites over
// sprites, and the mesh variants.
func meshScenes(t *testing.T) []benchVDP1Scene {
	t.Helper()
	var out []benchVDP1Scene
	for _, s := range enhancedVDP1Scenes(t) {
		out = append(out, s.benchVDP1Scene)
	}
	out = append(out, meshOverSpritesScene())
	return append(out, meshVariantScenes()...)
}

// meshRGBSprite is a 16-bit RGB normal sprite with the pmod bits
// extra, whose pixels have the MSB set, so shadow and half
// transparency over it blend.
func meshRGBSprite(extra uint16) func(x, y int16) benchCmd {
	return func(x, y int16) benchCmd {
		return benchCmd{pmod: 5<<3 | extra, srca: benchTexRGB / 8, size: benchSize32, xa: x, ya: y}
	}
}

// meshVariantScenes are scenes for each pixel write rule with mesh
// transparency and each rasterizer path a mesh draws through: mesh
// shadow, half transparency, Gouraud, and MSB-on over RGB sprites,
// stacked meshes, mesh followed by shadow, half transparency, and a
// replace, mesh distorted and scaled sprites, polylines, and lines,
// mesh under the user clip, and mesh in an 8-bit frame buffer.
func meshVariantScenes() []benchVDP1Scene {
	const mesh = 0x0100
	scene := func(name string, setup func(v *VDP1), f func(l *benchList)) benchVDP1Scene {
		return benchVDP1Scene{name: "mesh variant " + name, build: func() *VDP1 {
			v, l := benchVDP1()
			if setup != nil {
				setup(v)
			}
			f(l)
			l.end()
			return v
		}}
	}
	under := func(l *benchList) { benchGrid(l, 8, 5, 34, 36, meshRGBSprite(0)) }
	over := func(l *benchList, extra uint16) {
		benchGrid(l, 8, 5, 34, 36, func(x, y int16) benchCmd { return meshRGBSprite(extra)(x+13, y+11) })
	}
	polygons := func(l *benchList, extra, color uint16) {
		benchGrid(l, 2, 2, 120, 90, func(x, y int16) benchCmd { return benchPolygon(x+7, y+5, extra, color) })
	}
	// A scene whose draw outlasts a frame at the walker's cadence draws
	// once in the manual change mode, as vdp1FrameScenes does.
	manualWhenLong := func(scenes []benchVDP1Scene) []benchVDP1Scene {
		for i, s := range scenes {
			probe := s.build()
			benchVDP1Change(probe)
			for line := 0; line < vdp1DriveScanlines; line++ {
				probe.TickSystemCycles(benchVDP1WalkerTick)
			}
			if probe.drawActive {
				scenes[i] = manualDraw(s)
			}
		}
		return scenes
	}
	return manualWhenLong([]benchVDP1Scene{
		scene("shadow over RGB sprites", nil, func(l *benchList) { under(l); over(l, mesh|1) }),
		scene("half transparency over RGB sprites", nil, func(l *benchList) { under(l); over(l, mesh|3) }),
		scene("Gouraud half transparency over RGB sprites", nil, func(l *benchList) {
			under(l)
			benchGrid(l, 8, 5, 34, 36, func(x, y int16) benchCmd {
				c := meshRGBSprite(mesh|7)(x+13, y+11)
				c.grda = benchGRDA
				return c
			})
		}),
		scene("MSB-on over RGB sprites", nil, func(l *benchList) { under(l); over(l, mesh|0x8000) }),
		scene("stacked polygons", nil, func(l *benchList) {
			under(l)
			polygons(l, mesh, 0x801F)
			polygons(l, mesh|4, 0x83E0)
		}),
		scene("polygons then shadow", nil, func(l *benchList) {
			under(l)
			polygons(l, mesh, 0xFC00)
			polygons(l, 1, 0x8000)
		}),
		scene("polygons then half transparency", nil, func(l *benchList) {
			under(l)
			polygons(l, mesh|3, 0xFC00)
			polygons(l, 3, 0x801F)
		}),
		scene("polygons then sprites", nil, func(l *benchList) {
			under(l)
			polygons(l, mesh, 0xFC00)
			over(l, 0)
		}),
		scene("distorted and scaled sprites", nil, func(l *benchList) {
			under(l)
			benchGrid(l, 6, 3, 50, 70, func(x, y int16) benchCmd { return benchDistorted(x+4, y, mesh) })
			benchGrid(l, 4, 2, 80, 100, func(x, y int16) benchCmd {
				c := benchScaled(x+9, y+20, 70, 60)
				c.pmod |= mesh | 3
				return c
			})
		}),
		scene("polylines and lines", nil, func(l *benchList) {
			under(l)
			benchGrid(l, 6, 4, 50, 52, func(x, y int16) benchCmd {
				c := benchPolyline(x+2, y)
				c.pmod |= mesh
				return c
			})
			for i := int16(0); i < 40; i++ {
				c := benchLineGouraud(i*8, 0, 319-i*8, 223)
				c.pmod |= mesh | 3
				l.add(c)
			}
		}),
		scene("user clip", nil, func(l *benchList) {
			under(l)
			l.add(benchCmd{ctrl: 0x0008, xa: 40, ya: 30, xc: 250, yc: 180})
			polygons(l, mesh|0x0400, 0x83E0)
			polygons(l, mesh|0x0600|3, 0xFC1F)
		}),
		scene("8-bit", func(v *VDP1) { v.Write(0x00, 0x0001) }, func(l *benchList) {
			benchGrid(l, 8, 5, 34, 36, benchNormal8)
			benchGrid(l, 8, 5, 34, 36, func(x, y int16) benchCmd {
				c := benchNormal8(x+13, y+11)
				c.pmod |= mesh
				return c
			})
		}),
	})
}

// TestMeshMainSamplesMatchOff drives every mesh scene through the
// enhanced software renderer with mesh transparency off and on, at
// scale shifts 0 to 2, and holds the main samples drawn with it on to
// the pair drawn with it off, byte for byte: the main sample is what
// the pixel holds on hardware, through every op, erase, and CPU write,
// double interlace included. A scene without a mesh entry draws the
// same pair and frame with the option on as off.
func TestMeshMainSamplesMatchOff(t *testing.T) {
	for _, s := range meshScenes(t) {
		mesh := sceneHasMesh(s)
		for shift := uint32(0); shift <= 2; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", s.name, shift), func(t *testing.T) {
				off, _ := enhancedVDP1DriveConfig(t, s, enhanceConfig{shift: shift})
				defer off.close()
				on, _ := enhancedVDP1DriveConfig(t, s, enhanceConfig{shift: shift, meshVDP1: true, meshVDP2: true})
				defer on.close()
				if !mesh {
					for i := range off.vdp1FB {
						if !bytes.Equal(on.vdp1FB[i], off.vdp1FB[i]) {
							t.Fatalf("physical buffer %d differs with the option on at byte %d", i, firstDiff(on.vdp1FB[i], off.vdp1FB[i]))
						}
					}
					stride, height := off.framebufferStride(), off.displayHeight()
					equalRenderBytes(t, "frame", on.framebuffer()[:stride*height], off.framebuffer()[:stride*height])
					return
				}
				for i := range off.vdp1FB {
					single, doubled := off.vdp1FB[i], on.vdp1FB[i]
					n := len(single)
					if len(doubled) != 2*n {
						t.Fatalf("physical buffer %d holds %d bytes, want %d", i, len(doubled), 2*n)
					}
					if !bytes.Equal(doubled[:n], single) {
						t.Fatalf("physical buffer %d: main samples differ from the pair drawn with the option off at byte %d", i, firstDiff(doubled[:n], single))
					}
				}
			})
		}
	}
}

// sceneHasMesh reports whether the scene's list holds a drawing entry
// with mesh set.
func sceneHasMesh(s benchVDP1Scene) bool {
	v := s.build()
	benchVDP1Change(v)
	for line := 0; line < vdp1DriveScanlines; line++ {
		v.TickSystemCycles(benchVDP1WalkerTick)
	}
	for i := range v.ops {
		if v.ops[i].Pixel.Mesh != 0 {
			return true
		}
	}
	return false
}

// TestMeshActivationSoftware drives every mesh scene through the
// enhanced software renderer with mesh transparency on at scale shifts
// 0 and 1: a scene with a mesh entry activates it and doubles both
// halves of the pair, and a scene without one keeps the single sizes.
func TestMeshActivationSoftware(t *testing.T) {
	meshes := 0
	for _, s := range meshScenes(t) {
		if sceneHasMesh(s) {
			meshes++
		}
	}
	if meshes < 3 {
		t.Fatalf("%d scenes with a mesh entry, want the polygon mesh, sprite mesh, and mesh over sprites scenes", meshes)
	}
	for _, s := range meshScenes(t) {
		mesh := sceneHasMesh(s)
		for shift := uint32(0); shift <= 1; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", s.name, shift), func(t *testing.T) {
				e, _ := enhancedVDP1DriveConfig(t, s, enhanceConfig{shift: shift, meshVDP1: true, meshVDP2: true})
				defer e.close()
				if e.vdp2.enhance.meshActive != mesh {
					t.Fatalf("meshActive %v for a scene with mesh %v", e.vdp2.enhance.meshActive, mesh)
				}
				want := compute.VDP1FBSize << (2 * shift)
				if mesh {
					want *= 2
				}
				for i := range e.vdp1FB {
					if len(e.vdp1FB[i]) != want {
						t.Fatalf("physical buffer %d holds %d bytes, want %d", i, len(e.vdp1FB[i]), want)
					}
				}
			})
		}
	}
}

// TestActivateMeshCopiesPair holds the enhanced software renderer's
// activation to its form: each half of the pair is replaced by one of
// twice its size whose lower and upper halves both hold the half's
// bytes.
func TestActivateMeshCopiesPair(t *testing.T) {
	v1, v2 := benchVDP1Scenes()[0].build(), spriteVDP2()
	v2.setEnhance(enhanceConfig{meshVDP1: true, meshVDP2: true})
	e := newEnhancedRenderer(v2, v1)
	defer e.close()
	var before [2][]byte
	for i := range e.vdp1FB {
		for j := range e.vdp1FB[i] {
			e.vdp1FB[i][j] = byte(j*7 + i*3 + j>>9)
		}
		before[i] = bytes.Clone(e.vdp1FB[i])
	}
	e.activateMesh()
	for i := range e.vdp1FB {
		n := len(before[i])
		if len(e.vdp1FB[i]) != 2*n {
			t.Fatalf("physical buffer %d holds %d bytes, want %d", i, len(e.vdp1FB[i]), 2*n)
		}
		if !bytes.Equal(e.vdp1FB[i][:n], before[i]) || !bytes.Equal(e.vdp1FB[i][n:], before[i]) {
			t.Fatalf("physical buffer %d does not hold its bytes in both halves", i)
		}
	}
}

// TestExecMeshActivationGPUMatchesSoftware drives every mesh scene
// through the enhanced GPU renderer on the executing device and
// through the enhanced software renderer with mesh transparency on at
// scale shifts 0 and 1, and holds the device pair and the frame to the
// software renderer's: the activation submits the records taken before
// it against the old pair, and the next submission copies each old
// half into both halves of its replacement before anything draws into
// it or reads it. The executing device panics on a command over a
// released buffer, so the old buffers are held until the submission
// that copies them has completed. A scene without a mesh entry keeps
// the single sizes on the device.
func TestExecMeshActivationGPUMatchesSoftware(t *testing.T) {
	parent, subs := ComputeSources()
	for _, s := range meshScenes(t) {
		mesh := sceneHasMesh(s)
		for shift := uint32(0); shift <= 1; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", s.name, shift), func(t *testing.T) {
				var g *enhancedGPURenderer
				dev := &execDevice{}
				enhancedGPUVDP1MatchesConfig(t, s, enhanceConfig{shift: shift, meshVDP1: true, meshVDP2: true}, func(v2 *VDP2, v1 *VDP1) (*enhancedGPURenderer, error) {
					prog, err := hostgpu.Build(dev, nil, parent, subs...)
					if err != nil {
						t.Fatal(err)
					}
					g, err = newEnhancedGPURenderer(v2, v1, prog, gpuBatchLines>>shift)
					return g, err
				})
				// A scene without mesh has no row the host can send to the
				// second composite, so it dispatches none.
				if n := dev.runs["CompositeSideSpan"]; !mesh && n != 0 {
					t.Fatalf("%d second composite dispatches for a scene without mesh", n)
				}
				want := compute.VDP1FBSize << (2 * shift)
				if mesh {
					want *= 2
				}
				for i := range g.vdp1FB {
					if g.vdp1FB[i].Size() != want {
						t.Fatalf("physical buffer %d holds %d bytes, want %d", i, g.vdp1FB[i].Size(), want)
					}
				}
				for i := range g.staging {
					if n := len(g.staging[i].retired); n != 0 {
						t.Fatalf("region %d still holds %d retired buffers after the frames", i, n)
					}
				}
				if g.pairFrom[0] != nil {
					t.Fatal("a pair copy is still pending after the frames")
				}
			})
		}
	}
}

// TestMeshResyncEqualsSamples drives the mesh variant scenes through
// the enhanced software renderer with mesh transparency on, which
// leaves the halves' main and side samples apart, then resyncs the CPU
// pair and takes it: the copy writes each byte to both samples, so
// every pixel ends with its main and side samples equal.
func TestMeshResyncEqualsSamples(t *testing.T) {
	for _, s := range meshVariantScenes() {
		t.Run(s.name, func(t *testing.T) {
			e, v1 := enhancedVDP1DriveConfig(t, s, enhanceConfig{shift: 1, meshVDP1: true, meshVDP2: true})
			defer e.close()
			apart := false
			for i := range e.vdp1FB {
				n := len(e.vdp1FB[i]) / 2
				apart = apart || !bytes.Equal(e.vdp1FB[i][:n], e.vdp1FB[i][n:])
			}
			if !apart {
				t.Fatal("no pixel has its samples apart before the resync")
			}
			v1.resyncFB()
			e.takeFBWrites()
			for i := range e.vdp1FB {
				n := len(e.vdp1FB[i]) / 2
				if !bytes.Equal(e.vdp1FB[i][:n], e.vdp1FB[i][n:]) {
					t.Fatalf("physical buffer %d: the samples differ after the resync at byte %d", i, firstDiff(e.vdp1FB[i][:n], e.vdp1FB[i][n:]))
				}
			}
		})
	}
}

// meshListA writes a list of a grid of sprites and then a mesh polygon
// over the drawing area, the mesh at a late entry, and meshListB one
// whose first drawing entry is a polygon over the same area without
// mesh, keyed below the mesh polygon of list A.
func meshListA(v *VDP1) {
	l := &benchList{v: v}
	l.add(benchCmd{ctrl: 0x0009, xc: 319, yc: 223})
	l.add(benchCmd{ctrl: 0x000A})
	benchGrid(l, 8, 5, 34, 36, meshRGBSprite(0))
	l.add(fullScreenPolygon(0x0100, 0x83E0))
	l.end()
}

func meshListB(v *VDP1) {
	l := &benchList{v: v}
	l.add(benchCmd{ctrl: 0x0009, xc: 319, yc: 223})
	l.add(benchCmd{ctrl: 0x000A})
	l.add(fullScreenPolygon(0, 0x801F))
	benchGrid(l, 4, 2, 60, 80, meshRGBSprite(0))
	l.end()
}

// TestExecMeshStampsClearAcrossFrames drives frames whose lists
// alternate between a mesh polygon at a late entry (list A) and a
// polygon without mesh at an early entry over the same pixels (list
// B), through the enhanced GPU renderer on the executing device and
// the enhanced software renderer with mesh transparency on, and holds
// the device pair to the software pair. The keys restart with each
// frame's list, so a mesh stamp left by list A is above every key of
// list B's polygon: a frame after a frame with mesh must clear the mesh
// stamps, and the device pair shows it if it does not. A frame after a
// frame without mesh clears the order stamps alone, and both clear
// sizes must occur.
func TestExecMeshStampsClearAcrossFrames(t *testing.T) {
	parent, subs := ComputeSources()
	cfg := enhanceConfig{shift: 1, meshVDP1: true, meshVDP2: true}
	build := func() *VDP1 {
		v, _ := benchVDP1()
		meshListA(v)
		return v
	}
	dev := &execDevice{}
	prog, err := hostgpu.Build(dev, nil, parent, subs...)
	if err != nil {
		t.Fatal(err)
	}
	gv1, gv2 := build(), spriteVDP2()
	gv2.setEnhance(cfg)
	g, err := newEnhancedGPURenderer(gv2, gv1, prog, gpuBatchLines)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	sv1, sv2 := build(), spriteVDP2()
	sv2.setEnhance(cfg)
	e := newEnhancedRenderer(sv2, sv1)
	defer e.close()
	gd := &vdp1FrameDrive{v1: gv1, v2: gv2, g: g}
	sd := &vdp1FrameDrive{v1: sv1, v2: sv2, g: e}
	lists := []func(*VDP1){meshListA, meshListB, meshListB, meshListA, meshListB}
	for frame, list := range lists {
		list(gv1)
		list(sv1)
		gd.frame(frame + 2)
		sd.frame(frame + 2)
	}
	vdp1SubmitChange(t, gd, g.gpuRenderer)
	sd.change()
	e.vdp1Line(1)
	for i := range g.vdp1FB {
		if got, want := deviceBytes(t, g.gpuRenderer, g.vdp1FB[i]), []byte(e.vdp1FB[i]); !bytes.Equal(got, want) {
			t.Fatalf("physical buffer %d differs from the enhanced software renderer's at byte %d", i, firstDiff(got, want))
		}
	}
	whole := uint32(g.stamps.Size() / 4)
	sizes := map[uint32]int{}
	for _, n := range dev.clears {
		sizes[n]++
	}
	if sizes[whole] == 0 || sizes[whole/2] == 0 {
		t.Fatalf("stamp clears by size %v, want clears of the whole doubled stamps (%d words) and of the order stamps alone (%d)", sizes, whole, whole/2)
	}
}

// sideSpriteFB is a frame buffer's side samples made from its main
// samples: by blocks of 16 dots, the same pixel, a transparent dot, or
// the pixel with its priority, color calculation, window, and dot color
// bits changed.
func sideSpriteFB(main []byte, width int, is8bpp bool) []byte {
	side := bytes.Clone(main)
	size := 2
	if is8bpp {
		size = 1
	}
	for a := 0; a < len(main); a += size {
		pixel := a / size
		x, y := pixel%width, pixel/width
		switch (x/16 + y/16) % 3 {
		case 1:
			for i := range size {
				side[a+i] = 0
			}
		case 2:
			if is8bpp {
				side[a] ^= 0x95
			} else {
				side[a] ^= 0xC9
				side[a+1] ^= 0x55
			}
		}
	}
	return side
}

// TestMeshCompositeAveragesSamples renders VDP2 scenes with a sprite
// layer through three enhanced renderers at scale shifts 0 and 1: one
// whose pair holds the main samples, one whose pair holds the side
// samples, both with mesh transparency off, and one whose doubled pair
// holds both with it on and every side tile marked. The
// last frame must be the per-channel mean of the first two, dot for
// dot: each sample composited in full, its priority, color
// calculation, window, shadow, and color offset its own, then averaged.
// The scenes cover the 16-bit and 8-bit direct reads, the hi-res
// halving, the sprite window, the composite's color calculation and
// offset features, the field bootstrap of LSMD=3, and the rotated
// read. With only the tiles of a box marked, a dot takes the average
// exactly where its cell's row reads a marked tile, and keeps the main
// frame's value elsewhere.
func TestMeshCompositeAveragesSamples(t *testing.T) {
	byName := map[string]benchVDP2Scene{}
	for _, s := range benchVDP2Scenes() {
		byName[s.name] = s
	}
	scenes := []benchVDP2Scene{
		byName["six layers"],
		byName["sprite 8-bit"],
		byName["six layers W0 W1 sprite window"],
		byName["six layers composite features"],
		byName["six layers hi-res 640"],
		byName["six layers LSMD3"],
		{name: "rotated sprite read", build: func() (*VDP2, vdp1FBView) {
			v, fb := setupRotatedSpriteScene(t, 0x0001, 0x0000)
			for y := 0; y < 256; y++ {
				for x := 0; x < 512; x++ {
					if (x/8+y/8)%3 != 0 {
						setFBPixel16(fb, x, y, uint16(5+4*((x/32+y/32)&1)))
					}
				}
			}
			return v, fb
		}},
	}
	for _, s := range scenes {
		if s.build == nil {
			t.Fatal("a named scene is missing")
		}
		for shift := uint32(0); shift <= 1; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", s.name, shift), func(t *testing.T) {
				all := allSideTiles()
				var part sideTiles
				part.mark(64<<shift, 32<<shift, 128<<shift-1, 64<<shift-1, shift)
				var lines []lineRecord
				var stride int
				render := func(tiles *sideTiles, fill func(fb vdp1FBView) []byte) []byte {
					mesh := tiles != nil
					v, fb := s.build()
					v.setEnhance(enhanceConfig{shift: shift, meshVDP1: mesh, meshVDP2: mesh})
					if mesh {
						v.enhance.meshActive = true
						v.enhance.side = [2]sideTiles{*tiles, *tiles}
					}
					defer func() { lines = v.rows.lines[:v.ActiveLines()] }()
					e := newEnhancedRenderer(v, NewVDP1(NewSCU()))
					defer e.close()
					px := fill(fb)
					for i := range e.vdp1FB {
						if len(e.vdp1FB[i]) != len(px) {
							t.Fatalf("pair half %d holds %d bytes, want %d", i, len(e.vdp1FB[i]), len(px))
						}
						copy(e.vdp1FB[i], px)
					}
					renderFrame(v, e, fb, nil)
					stride = e.framebufferStride()
					return bytes.Clone(e.framebuffer()[:e.framebufferStride()*e.displayHeight()])
				}
				main := func(fb vdp1FBView) []byte { return expandFB(fb.data, fb.width, fb.is8bpp, shift) }
				side := func(fb vdp1FBView) []byte {
					return expandFB(sideSpriteFB(fb.data, fb.width, fb.is8bpp), fb.width, fb.is8bpp, shift)
				}
				both := func(fb vdp1FBView) []byte { return append(main(fb), side(fb)...) }
				a := render(nil, main)
				b := render(nil, side)
				got := render(&all, both)
				if len(got) != len(a) || len(b) != len(a) {
					t.Fatalf("frame lengths %d, %d, %d", len(a), len(b), len(got))
				}
				differ := 0
				for i := range a {
					if a[i] != b[i] {
						differ++
					}
					if want := byte((uint32(a[i]) + uint32(b[i])) / 2); got[i] != want {
						t.Fatalf("byte %d (pixel %d) = %#02x, want the mean of %#02x and %#02x", i, i/4, got[i], a[i], b[i])
					}
				}
				if differ == 0 {
					t.Fatal("the main and side frames are equal: nothing was averaged")
				}
				if s.name == "six layers LSMD3" {
					// Its rows' records are the field's, which the native
					// row walk below does not follow.
					return
				}
				// With the tiles of native frame buffer columns 64 to 127
				// by rows 32 to 63 marked, a native dot takes the average
				// exactly when its row reads the frame buffer rotated or
				// directly from a marked tile row, the dot's cell reading
				// the tile of its first column after the hi-res halving.
				partial := render(&part, both)
				n := 1 << shift
				var blended, kept int
				for _, rec := range lines {
					if !hasComposite(&rec) {
						continue
					}
					sr := rec.Comp.SpriteRow
					for x := range int(rec.Comp.Width) {
						avg := false
						switch sr.Mode {
						case screen.SpriteReadRotated:
							avg = true
						case screen.SpriteRead16, screen.SpriteRead8:
							halve := uint32(0)
							if sr.Mode == screen.SpriteRead16 {
								halve = sr.Halve
							}
							row := int(sr.Row / (uint32(sr.Width) * spriteRowBytes(&sr)))
							tile := x / screen.CellDots >> halve
							avg = row >= 32 && row < 64 && tile >= 8 && tile < 16
						}
						want := a
						if avg {
							want = got
						}
						for j := range n {
							for i := range n {
								off := (int(rec.Comp.FBRow)*n+j)*stride + (x*n+i)*4
								if !bytes.Equal(partial[off:off+4], want[off:off+4]) {
									t.Fatalf("native row %d dot %d sub-dot %d,%d: %x, want %x (average %v)", rec.Comp.FBRow, x, i, j, partial[off:off+4], want[off:off+4], avg)
								}
							}
						}
						off := int(rec.Comp.FBRow)*n*stride + x*n*4
						switch {
						case !avg:
							kept++
						case !bytes.Equal(got[off:off+4], a[off:off+4]):
							blended++
						}
					}
				}
				if blended == 0 || kept == 0 && s.name != "rotated sprite read" {
					t.Fatalf("partial tiles: %d dots averaged apart from the main frame, %d kept", blended, kept)
				}
			})
		}
	}
}

// BenchmarkMeshComposite renders the six-layer scene's frame through
// the enhanced software renderer at scale shift 1 with mesh
// transparency off, on with no side tile marked, where every row takes
// one composite, on with every tile marked, where every dot takes the
// second composite and the average, and on with the tiles of a 32 by
// 16 native box marked, where only its cells do.
func BenchmarkMeshComposite(b *testing.B) {
	byName := map[string]benchVDP2Scene{}
	for _, s := range benchVDP2Scenes() {
		byName[s.name] = s
	}
	s := byName["six layers"]
	for _, mode := range []struct {
		name             string
		mesh, rows, part bool
	}{
		{"off", false, false, false},
		{"on empty", true, false, false},
		{"on every row", true, true, false},
		{"on a part", true, false, true},
	} {
		b.Run(mode.name, func(b *testing.B) {
			v, fb := s.build()
			v.setEnhance(enhanceConfig{shift: 1, meshVDP1: mode.mesh, meshVDP2: mode.mesh})
			v.enhance.meshActive = mode.mesh
			if mode.rows {
				all := allSideTiles()
				v.enhance.side = [2]sideTiles{all, all}
			}
			if mode.part {
				var part sideTiles
				part.mark(64, 64, 127, 95, 1)
				v.enhance.side = [2]sideTiles{part, part}
			}
			e := newEnhancedRenderer(v, NewVDP1(NewSCU()))
			defer e.close()
			main := expandFB(fb.data, fb.width, fb.is8bpp, 1)
			for i := range e.vdp1FB {
				copy(e.vdp1FB[i], main)
				if mode.mesh {
					copy(e.vdp1FB[i][len(main):], expandFB(sideSpriteFB(fb.data, fb.width, fb.is8bpp), fb.width, fb.is8bpp, 1))
				}
			}
			renderFrame(v, e, fb, nil)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				renderFrame(v, e, fb, nil)
			}
		})
	}
}

// allSideTiles is a half's side tiles with every tile marked.
func allSideTiles() sideTiles {
	var all sideTiles
	all.mark(0, 0, 1<<20, 1<<20, 0)
	return all
}

// sideTileRect reports whether exactly the tiles of columns cx0
// through cx1 by rows cy0 through cy1 of t are marked, and set is true
// exactly when one is.
func sideTileRect(t *sideTiles, cx0, cy0, cx1, cy1 int) bool {
	any := false
	for y := range sideTileRows {
		for x := range sideTileCols {
			on := t.rows[y][x>>6]>>(x&63)&1 != 0
			if on != (x >= cx0 && x <= cx1 && y >= cy0 && y <= cy1) {
				return false
			}
			any = any || on
		}
	}
	return any == t.set
}

// TestTrackSide holds a half's tiles to their rules: a mesh entry marks
// the tiles its box touches, cut to its system clip, in physical rows
// under double interlace and a tile of N native dots at scale N; an
// entry without mesh leaves them; an erase clears the tiles it covers
// whole and keeps those it covers in part; and each half has its own.
// The frame's tiles, taken at the frame start, take a mesh's marks too,
// since an entry held for its records can be taken after the frame
// start into the half the frame displays, and keep them through an
// erase.
func TestTrackSide(t *testing.T) {
	var e enhanceState
	mesh := draw.DrawOp{Kind: draw.OpScaledSprite, X: [4]int32{-10, 0, 40, 0}, Y: [4]int32{20, 0, 60, 0}, CharW: 8, CharH: 8}
	mesh.Pixel = draw.PixelParams{Side: 1, SideMesh: 1, ClipX: 319, ClipY: 223, FBWidth: 512, FBHeight: 256}
	e.trackSide(&mesh, 1)
	if !sideTileRect(&e.side[1], 0, 2, 5, 7) || e.side[0].set {
		t.Fatalf("after a mesh over columns 0 to 40 and rows 20 to 60: half 0 set %v, half 1 not tiles 0-5 by 2-7", e.side[0].set)
	}
	if !sideTileRect(&e.frameSide[1], 0, 2, 5, 7) || e.frameSide[0].set {
		t.Fatalf("a mesh taken after the frame start: the frame's tiles of half 0 set %v, of half 1 not tiles 0-5 by 2-7", e.frameSide[0].set)
	}
	plain := mesh
	plain.Pixel.SideMesh = 0
	plain.X[0], plain.X[2] = 100, 300
	e.trackSide(&plain, 1)
	if !sideTileRect(&e.side[1], 0, 2, 5, 7) {
		t.Fatal("an entry without mesh changed the tiles")
	}
	var die enhanceState
	d := mesh
	d.Pixel.DIE, d.Pixel.ClipY = 1, 447
	d.Y[0], d.Y[2] = 300, 401
	die.trackSide(&d, 0)
	if !sideTileRect(&die.side[0], 0, 18, 5, 25) {
		t.Fatal("a mesh under double interlace over rows 300 to 401 did not mark physical rows 150 to 200's tiles 18-25")
	}
	var scaled enhanceState
	s := mesh
	s.X[0], s.X[2], s.Y[0], s.Y[2] = 32, 47, 0, 15
	s.Pixel.ScaleShift, s.Pixel.ClipX, s.Pixel.ClipY = 1, 639, 447
	scaled.trackSide(&s, 0)
	if !sideTileRect(&scaled.side[0], 2, 0, 2, 0) {
		t.Fatal("a mesh over scaled columns 32 to 47 at scale 2 did not mark tile 2 alone")
	}
	erase := draw.DrawOp{Kind: draw.OpErase, X: [4]int32{0, 0, 319, 0}, Y: [4]int32{30, 0, 223, 0}}
	erase.Pixel = draw.PixelParams{Side: 1, FBWidth: 512, FBHeight: 256}
	e.trackSide(&erase, 1)
	if !sideTileRect(&e.side[1], 0, 2, 5, 3) {
		t.Fatal("an erase over rows 30 to 223 did not clear tile rows 4-7 alone, keeping rows 2-3 it covers in part")
	}
	erase.Y[0] = 0
	e.trackSide(&erase, 1)
	if e.side[1].set {
		t.Fatal("an erase covering every marked tile left one")
	}
	if !sideTileRect(&e.frameSide[1], 0, 2, 5, 7) {
		t.Fatal("an erase changed the frame's tiles")
	}
}

// TestSideReachAndParams holds a row's VDP1 decision to the frame's
// tiles and its second composite's params to the first's: a direct read
// whose buffer row is outside the marked tile rows, a row of the other
// half, a row without a sprite read, and a row without a composite
// mark no cell; a direct read in a marked tile row marks the cells
// whose first column is in a marked tile, by the hi-res halving for a
// 16-bit read and without it for an 8-bit one; a rotated read marks
// every cell while a tile is marked; sideCells clears the record's
// row of cells first, leaves the other records' rows, sets the record's
// row flag by whether it marked a cell, and marks none for a row
// reading no half. The params move
// the read by the half and place the layer rows at the slot, keeping the
// output row and field bootstrap, a rotated read's row moved by the
// half's rows.
func TestSideReachAndParams(t *testing.T) {
	v := benchVDP2()
	v.enhance.frameSide[0].mark(16, 40, 31, 59, 0)
	rec := lineRecord{NSpans: 1}
	rec.Spans[0] = spanWord(entryComposite, 0)
	rec.Comp.Width, rec.Comp.FBRow, rec.Comp.FieldBootstrap = 640, 77, 1
	const half = compute.VDP1FBSize << 2
	var side screen.CompositeParams
	cells := make([]uint32, 40)
	direct := func(row int, mode, halve uint32) {
		rec.Comp.SpriteRow = screen.SpriteRow{Mode: mode, Width: 1024, Height: 512, Halve: halve, Row: uint32(row * 1024 * int(2-mode/screen.SpriteRead8))}
	}
	marked := func(want ...int) bool {
		for c := range cells {
			if (cells[c] != 0) != slices.Contains(want, c) {
				return false
			}
		}
		return true
	}
	reach := func(h uint32) bool {
		clear(cells)
		return v.sideReach(cells, &rec, h)
	}
	direct(39, screen.SpriteRead16, 0)
	if reach(0) || !marked() {
		t.Fatal("a row above the marked tiles marked a cell")
	}
	direct(64, screen.SpriteRead16, 0)
	if reach(0) || !marked() {
		t.Fatal("a row below the marked tiles marked a cell")
	}
	direct(40, screen.SpriteRead16, 0)
	if reach(1) || !marked() {
		t.Fatal("a row of the other half marked a cell")
	}
	if !reach(0) || !marked(2, 3) {
		t.Fatalf("a row in the marked tiles marked %v, want cells 2 and 3", cells)
	}
	direct(63, screen.SpriteRead16, 1)
	if !reach(0) || !marked(4, 5, 6, 7) {
		t.Fatalf("a hi-res row marked %v, want cells 4 to 7", cells)
	}
	direct(40, screen.SpriteRead8, 1)
	if !reach(0) || !marked(2, 3) {
		t.Fatalf("an 8-bit row marked %v, want cells 2 and 3", cells)
	}
	direct(40, screen.SpriteRead16, 0)
	sideParams(&side, &rec, half, 5)
	if side.SpriteRow.Row != rec.Comp.SpriteRow.Row+half || side.Y != 5 || side.FBRow != 77 || side.FieldBootstrap != 1 || side.Width != 640 {
		t.Fatalf("second composite %+v", side)
	}
	subs := []lineRecord{rec, rec}
	subs[1].Comp.SpriteRow.Row = 0
	cols := len(cells)
	if got := int(screen.SideCellCols(int32(v.frame.width))); got != cols {
		t.Fatalf("the scene's record row is %d cells, the test's %d", got, cols)
	}
	recCells := make(compute.SideCells, 2*cols)
	rowFlags := compute.RowFlags{7, 7}
	recCells[cols+30] = 1
	reachOk := v.sideCells(recCells, rowFlags, 1, subs, 0, true)
	copy(cells, recCells[cols:])
	if !reachOk || !marked(2, 3) || slices.ContainsFunc(recCells[:cols], func(c uint32) bool { return c != 0 }) || !slices.Equal(rowFlags, compute.RowFlags{7, 1}) {
		t.Fatalf("record 1's cells %v row flags %v, want cells 2 and 3 alone in its row and its flag 1", recCells, rowFlags)
	}
	reachOk = v.sideCells(recCells, rowFlags, 1, subs, 0, false)
	copy(cells, recCells[cols:])
	if reachOk || !marked() || !slices.Equal(rowFlags, compute.RowFlags{7, 0}) {
		t.Fatalf("a record reading no half marked %v, row flags %v", cells, rowFlags)
	}
	rec.Comp.SpriteRow = screen.SpriteRow{Mode: screen.SpriteReadRotated, Width: 1024, Height: 512, Shift: 1, Parity: 1}
	sideParams(&side, &rec, half, 5)
	if !reach(0) || slices.Contains(cells, 0) || side.SpriteRow.Parity != 1+half/(1024*2)>>1 {
		t.Fatalf("rotated read: cells %v, parity %d", cells, side.SpriteRow.Parity)
	}
	v.enhance.frameSide[0] = sideTiles{}
	if reach(0) {
		t.Fatal("a rotated read with no tile marked marked a cell")
	}
	v.enhance.frameSide[0].mark(16, 40, 31, 59, 0)
	rec.Comp.SpriteRow = screen.SpriteRow{Mode: screen.SpriteReadNone}
	if reach(0) {
		t.Fatal("a row without a sprite read marked a cell")
	}
	direct(45, screen.SpriteRead16, 0)
	rec.NSpans = 0
	if reach(0) {
		t.Fatal("a row without a composite marked a cell")
	}
}

// TestSideRowsInactiveLine holds the GPU's staging of the second
// composite to the line's activity: a record that reaches the marked
// tiles and checked a layer takes the second composite on an active
// line, and on an inactive line, whose derived records are left from an
// earlier line, its row flag and cells are cleared and none of its
// slots takes the second composite or the builder.
func TestSideRowsInactiveLine(t *testing.T) {
	v := benchVDP2()
	v.enhance.frameSide[0].mark(16, 40, 31, 59, 0)
	rec := lineRecord{NSpans: 2}
	rec.Spans[0] = spanWord(entryNBGCell, 0)
	rec.Spans[1] = spanWord(entryComposite, 0)
	rec.NBG[0].Screen.Checker = true
	rec.Comp.Width = int32(v.frame.width)
	rec.Comp.SpriteRow = screen.SpriteRow{Mode: screen.SpriteRead16, Width: 1024, Height: 512, Row: 40 * 1024 * 2}
	cols := int(screen.SideCellCols(int32(v.frame.width)))
	g := &gpuRenderer{
		vdp2:        v,
		cellView:    make([]uint32, 2*cols),
		rowFlagView: make([]uint32, 2),
		sideSlot:    make([]bool, 2),
		checkSlot:   make([]bool, 2),
		sideView:    make([]screen.CompositeParams, 2),
		buildView:   make([]screen.SideBuildParams, 2),
	}
	src := []lineRecord{rec}
	g.sideRows(src, 1, 0, 0, true)
	if g.rowFlagView[1] != 1 || !g.sideSlot[1] || !g.checkSlot[1] || g.cellView[cols+2] == 0 {
		t.Fatalf("active line: row flag %d side %v checked %v cells %v, want the second composite", g.rowFlagView[1], g.sideSlot[1], g.checkSlot[1], g.cellView[cols:])
	}
	for c := range g.cellView {
		g.cellView[c] = 1
	}
	g.sideRows(src, 1, 0, 0, false)
	if g.rowFlagView[1] != 0 || g.sideSlot[1] || g.checkSlot[1] || slices.ContainsFunc(g.cellView[cols:], func(c uint32) bool { return c != 0 }) {
		t.Fatalf("inactive line: row flag %d side %v checked %v cells %v, want none", g.rowFlagView[1], g.sideSlot[1], g.checkSlot[1], g.cellView[cols:])
	}
	if g.cellView[0] != 1 {
		t.Fatal("an inactive line cleared another record's cells")
	}
}

// TestCompositeSideSpanInPlace holds the second composite to its form:
// a row slot whose flag is 0 is left as the first composite wrote it,
// and a flagged slot's dots in a marked cell end as the per-channel
// mean of the first composite's value and what CompositeSpan writes
// there, at the row and, under the field bootstrap, at the other
// field's row, while its dots in an unmarked cell keep the first
// composite's value.
func TestCompositeSideSpanInPlace(t *testing.T) {
	byName := map[string]benchVDP2Scene{}
	for _, s := range benchVDP2Scenes() {
		byName[s.name] = s
	}
	for _, boot := range []uint32{0, 1} {
		v, fb := byName["six layers"].build()
		r := newSoftwareRenderer(v)
		renderFrame(v, r, fb, nil)
		// The last row rendered, whose layer rows the renderer's row slot
		// 0 still holds.
		rec := v.rows.lines[v.ActiveLines()-1]
		placeRow(&rec, 0)
		in := r.in
		in.Sprite = fb.data
		width := rec.Comp.Width
		out := make(compute.Framebuffer, int(width)*int(v.ActiveLines()+2))
		p := rec.Comp
		p.FBRow, p.FieldBootstrap = 4, boot
		const first = 0xFF102030
		for x := range width {
			out[4*width+x] = first
			out[(4^int32(boot))*width+x] = first
		}
		flags := make(compute.RowFlags, 1024)
		cells := make(compute.SideCells, 1024)
		for c := range cells {
			cells[c] = 1
		}
		before := append(compute.Framebuffer(nil), out...)
		screen.CompositeSideSpan(&in, out, flags, cells, &p, 0, width)
		if !bytes.Equal(framebufferBytes(out), framebufferBytes(before)) {
			t.Fatalf("bootstrap %d: a slot flagged 0 was changed", boot)
		}
		// The record's row of cells marks the even cells alone.
		cols := screen.SideCellCols(width)
		for c := range cols {
			cells[p.Y*cols+c] = uint32(1 - c&1)
		}
		second := make(compute.Framebuffer, len(out))
		screen.CompositeSpan(&in, second, &p, 0, width)
		flags[p.Y] = 1
		screen.CompositeSideSpan(&in, out, flags, cells, &p, 0, width)
		for x := range width {
			s := second[4*width+x]
			want := uint32(first)
			if x/screen.CellDots&1 == 0 {
				want = 0
				for sh := uint(0); sh < 32; sh += 8 {
					want |= ((first>>sh&0xFF + s>>sh&0xFF) / 2) << sh
				}
			}
			rows := []int32{4}
			if boot != 0 {
				rows = append(rows, 4^int32(boot))
			}
			for _, row := range rows {
				if got := out[row*width+x]; got != want {
					t.Fatalf("bootstrap %d row %d dot %d (cell %d): %#08x, want %#08x from the first %#08x and second %#08x", boot, row, x, x/screen.CellDots, got, want, uint32(first), s)
				}
			}
		}
	}
}

// TestMeshOpsTablePerRegion holds a staging region's mesh-op table to
// its form: putting a side mesh op sets the bit of its ordinal, a side
// op without mesh sets none, and the region's reset clears the bits it
// set.
func TestMeshOpsTablePerRegion(t *testing.T) {
	parent, subs := ComputeSources()
	prog, err := hostgpu.Build(&execDevice{}, nil, parent, subs...)
	if err != nil {
		t.Fatal(err)
	}
	v1, v2 := benchVDP1Scenes()[0].build(), spriteVDP2()
	v2.setEnhance(enhanceConfig{meshVDP1: true, meshVDP2: true})
	g, err := newEnhancedGPURenderer(v2, v1, prog, gpuBatchLines)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	s := &g.staging[g.cur]
	op := draw.DrawOp{Kind: draw.OpPolygon, Seq: 37}
	op.Pixel.Side = 1
	g.putOp(s, &op, 0)
	if s.meshOpsSet || *s.meshOpsView != (compute.MeshOps{}) {
		t.Fatal("a side op without mesh set a bit")
	}
	op.Pixel.SideMesh = 1
	g.putOp(s, &op, 0)
	if !s.meshOpsSet || s.meshOpsView[1] != 1<<5 {
		t.Fatalf("ordinal 37: word 1 is %#x, want bit 5 set", s.meshOpsView[1])
	}
	g.resetStaging(g.cur)
	if s.meshOpsSet || *s.meshOpsView != (compute.MeshOps{}) {
		t.Fatal("the region's reset left bits set")
	}
}

// TestMeshActiveRendererOpensDoubled opens each enhanced renderer with
// mesh transparency already activated, as a renderer reopened after the
// activation is: the pair, and on the device the stamps, are doubled
// from the start.
func TestMeshActiveRendererOpensDoubled(t *testing.T) {
	cfg := enhanceConfig{shift: 1, meshVDP1: true, meshVDP2: true}
	v1, v2 := benchVDP1Scenes()[0].build(), spriteVDP2()
	v2.setEnhance(cfg)
	v2.enhance.meshActive = true
	e := newEnhancedRenderer(v2, v1)
	for i := range e.vdp1FB {
		if want := 2 * compute.VDP1FBSize << 2; len(e.vdp1FB[i]) != want {
			t.Fatalf("software physical buffer %d holds %d bytes, want %d", i, len(e.vdp1FB[i]), want)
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
	defer g.close()
	single := bufferSizes(1, 0, 0, 0, g.fbPixels, 1, 1, false)
	for i := range g.vdp1FB {
		if want := 2 * single.pairBytes; g.vdp1FB[i].Size() != want {
			t.Fatalf("device physical buffer %d holds %d bytes, want %d", i, g.vdp1FB[i].Size(), want)
		}
	}
	if want := 2 * single.stamps * 4; g.stamps.Size() != want {
		t.Fatalf("device stamps hold %d bytes, want %d", g.stamps.Size(), want)
	}
}
