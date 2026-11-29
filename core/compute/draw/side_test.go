// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"

	"github.com/user-none/erings/core/compute"
)

// sideParams is p as an op drawn with side samples carries it, as the
// enhanced renderers derive it (Side, SideMesh with Mesh cleared) and
// generate runs it, in pass with its route.
func sideParams(p PixelParams, pass uint32) PixelParams {
	p.Side = 1
	p.SideMesh = p.Mesh
	p.Mesh = 0
	p.Pass = pass
	p.Route = pixelRoute(&p)
	return p
}

// TestSimpleWriteSide checks that a plain replace drawn with side
// samples is not a simple write, so its dots go through PutDot and
// reach the side samples.
func TestSimpleWriteSide(t *testing.T) {
	p := PixelParams{ClipX: 319, ClipY: 223, FBWidth: 512}
	if !SimpleWrite(&p) {
		t.Fatal("a plain replace is not a simple write")
	}
	side := sideParams(p, PassStore)
	if SimpleWrite(&side) {
		t.Fatal("a plain replace drawn with side samples is a simple write")
	}
}

// TestMeshParity holds MeshParity to Admits: a mesh draws exactly the
// pixels whose mesh parity is 0, native and at scale, without double
// interlace and on the drawn field under it.
func TestMeshParity(t *testing.T) {
	for shift := uint32(0); shift <= 2; shift++ {
		for _, die := range []uint32{0, 1} {
			for _, dil := range []uint32{0, 1} {
				p := PixelParams{Mesh: 1, DIE: die, DILOdd: dil, ScaleShift: shift, ClipX: 1 << 12, ClipY: 1 << 12}
				noMesh := p
				noMesh.Mesh = 0
				for y := int32(0); y < 40; y++ {
					for x := int32(0); x < 40; x++ {
						if !Admits(&noMesh, x, y) {
							continue
						}
						even := MeshParity(x, PhysicalRow(&p, y), shift, die, dil) == 0
						if Admits(&p, x, y) != even {
							t.Fatalf("shift %d DIE %d DIL %d (%d,%d): mesh admits %v, mesh parity even %v", shift, die, dil, x, y, Admits(&p, x, y), even)
						}
					}
				}
			}
		}
	}
}

// sideCompose is the side pixel write composed by hand from the gate,
// the read, the combine, and the store: the dot applied to the pixel's
// mesh sample, the main sample at even mesh parity and the side sample
// at odd, and to the other sample too unless the op is a mesh.
func sideCompose(fb compute.VDP1FB, p *PixelParams, x, y int32, pixel, gouraud uint32) {
	if !Admits(p, x, y) {
		return
	}
	row := PhysicalRow(p, y)
	index := uint32(row*p.FBWidth + x)
	half := uint32(len(fb)) / 2
	bases := []uint32{0, half}
	if MeshParity(x, row, p.ScaleShift, p.DIE, p.DILOdd) != 0 {
		bases = []uint32{half, 0}
	}
	if p.SideMesh != 0 {
		bases = bases[:1]
	}
	for _, base := range bases {
		d := uint32(0)
		if ReadsDestination(p) {
			d = uint32(fb.U16BE(base + index*2))
		}
		out := Combine(p, d, pixel, gouraud)
		if out == NoStore {
			continue
		}
		if p.Is8bpp {
			fb.PutU8(base+index, uint8(out))
		} else {
			fb.PutU16BE(base+index*2, uint16(out))
		}
	}
}

// TestPutDotSideRules checks PutDot in the store pass for an op drawn
// with side samples against the rules composed by hand, over every
// mode, MSB-on, both pixel sizes, mesh on and off, main and side
// destinations lit, dim, and zero in every pairing, pixels of both mesh
// parities, and a rejected position.
func TestPutDotSideRules(t *testing.T) {
	want, got := make(compute.VDP1FB, 2*compute.VDP1FBSize), make(compute.VDP1FB, 2*compute.VDP1FBSize)
	half := uint32(compute.VDP1FBSize)
	dsts := []uint32{0x7FFF, 0xFFFF, 0, 0x8421}
	for cc := uint32(0); cc < 8; cc++ {
		for _, msb := range []uint32{0, 1} {
			for _, bpp8 := range []bool{false, true} {
				for _, mesh := range []uint32{0, 1} {
					p := PixelParams{CC: cc, MSBOn: msb, Mesh: mesh, Is8bpp: bpp8, ClipX: 319, ClipY: 223, FBWidth: 512}
					if bpp8 || msb != 0 {
						p.CC = 0
					}
					if bpp8 {
						p.MSBOn = 0
					}
					p = sideParams(p, PassStore)
					for i, mainDst := range dsts {
						for j, sideDst := range dsts {
							x, y := int32(10+i), int32(20+j)
							index := uint32(y*p.FBWidth + x)
							for _, fb := range []compute.VDP1FB{want, got} {
								fb.PutU16BE(index*2, uint16(mainDst))
								fb.PutU16BE(half+index*2, uint16(sideDst))
							}
							PutDot(&Buffers{FB: got}, &p, x, y, 0x0C63, 0x7FFF, 0, &DotValues{})
							sideCompose(want, &p, x, y, 0x0C63, 0x7FFF)
							if !bytes.Equal(got, want) {
								t.Fatalf("cc %d msb %d 8bpp %t mesh %d (%d,%d) main %#04x side %#04x: PutDot differs from the rules", p.CC, msb, bpp8, mesh, x, y, mainDst, sideDst)
							}
						}
					}
					PutDot(&Buffers{FB: got}, &p, 320, 20, 0x0C63, 0, 0, &DotValues{})
					if !bytes.Equal(got, want) {
						t.Fatalf("cc %d: a rejected dot stored", cc)
					}
				}
			}
		}
	}
}

// sideOp is one op of a random sequence on one pixel.
type sideOp struct {
	cc, msb, mesh uint32
	pixel, g      uint32
}

// TestPutDotSideParityIdentity draws random sequences of ops, with and
// without mesh, over every mode, through PutDot with side samples on
// two pixels of opposite mesh parity, and through PutDot without them
// on the same two pixels of a single-sample buffer, as the walk draws
// them. At each pixel the main sample must end as the single-sample
// pixel, what the pixel holds on hardware, and the side sample as the
// single-sample pixel of the opposite parity. It runs native and at
// scale, in both pixel sizes, and under double interlace on the drawn
// field.
func TestPutDotSideParityIdentity(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, bpp8 := range []bool{false, true} {
		for shift := uint32(0); shift <= 2; shift++ {
			for _, die := range []uint32{0, 1} {
				for _, dil := range []uint32{0, 1} {
					if die == 0 && dil == 1 {
						continue
					}
					name := fmt.Sprintf("8bpp %t shift %d DIE %d DIL %d", bpp8, shift, die, dil)
					n := int32(1) << shift
					// The drawn field's row and two columns of opposite
					// mesh parity on it, in scaled dots.
					y := (6 + int32(dil)) * n
					xs := [2]int32{4 * n, 5 * n}
					base := PixelParams{Is8bpp: bpp8, DIE: die, DILOdd: dil, ScaleShift: shift, FBWidth: 512 << shift, ClipX: 320<<shift - 1, ClipY: 448<<shift - 1}
					row := PhysicalRow(&base, y)
					for seq := 0; seq < 400; seq++ {
						size := uint32(compute.VDP1FBSize << (2 * shift))
						single := make(compute.VDP1FB, size)
						doubled := make(compute.VDP1FB, 2*size)
						start := uint32(rng.Intn(0x10000))
						get := func(fb compute.VDP1FB, base, index uint32) uint32 {
							if bpp8 {
								return uint32(fb.U8(base + index))
							}
							return uint32(fb.U16BE(base + index*2))
						}
						put := func(fb compute.VDP1FB, base, index uint32) {
							if bpp8 {
								fb.PutU8(base+index, uint8(start))
							} else {
								fb.PutU16BE(base+index*2, uint16(start))
							}
						}
						var idx [2]uint32
						for k, x := range xs {
							idx[k] = uint32(row*base.FBWidth + x)
							put(single, 0, idx[k])
							put(doubled, 0, idx[k])
							put(doubled, size, idx[k])
						}
						var ops []sideOp
						for range 1 + rng.Intn(6) {
							ops = append(ops, sideOp{cc: uint32(rng.Intn(8)), msb: uint32(rng.Intn(4) / 3), mesh: uint32(rng.Intn(2)), pixel: uint32(rng.Intn(0x10000)), g: uint32(rng.Intn(0x8000))})
						}
						for _, o := range ops {
							p := base
							p.CC, p.MSBOn, p.Mesh = o.cc, o.msb, o.mesh
							if bpp8 || o.msb != 0 {
								p.CC = 0
							}
							if bpp8 {
								p.MSBOn = 0
							}
							side := sideParams(p, PassStore)
							for _, x := range xs {
								PutDot(&Buffers{FB: single}, &p, x, y, o.pixel, o.g, 0, &DotValues{})
								PutDot(&Buffers{FB: doubled}, &side, x, y, o.pixel, o.g, 0, &DotValues{})
							}
						}
						for k := range xs {
							gotMain, gotSide := get(doubled, 0, idx[k]), get(doubled, size, idx[k])
							wantMain, wantSide := get(single, 0, idx[k]), get(single, 0, idx[1-k])
							if gotMain != wantMain || gotSide != wantSide {
								t.Fatalf("%s sequence %d %+v pixel %d: main %#04x side %#04x, want the pixel's own %#04x and the opposite parity's %#04x", name, seq, ops, k, gotMain, gotSide, wantMain, wantSide)
							}
						}
					}
				}
			}
		}
	}
}

// TestSideRoundsMatchStore draws random sequences of ops with side
// samples, with and without mesh, over every mode, onto one pixel in
// the store pass, and in rounds of the device's passes: the tag pass
// of each round's ops, the write pass, and ResolveSide, the lists
// cleared per round and the stamps kept across rounds as the renderer
// keeps them within a frame, every op keyed above the ones before it,
// the mesh-op table marking the mesh ops. Both samples must end the
// same both ways. It covers pixels of both mesh parities, native, at
// scale, and under double interlace; mesh and non-mesh replace dots on
// the order and mesh stamps in one round and across rounds; fragments
// before and after replace dots of either kind; mesh fragments; and
// both ResolveSide walks.
func TestSideRoundsMatchStore(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	const width, height = 64, 64
	const stampWords = 2 * width * height
	walks := [2]int{}
	for _, cfg := range []struct{ shift, die, dil uint32 }{{0, 0, 0}, {1, 0, 0}, {0, 1, 1}, {1, 1, 0}} {
		for _, bpp8 := range []bool{false, true} {
			for seq := 0; seq < 1500; seq++ {
				base := PixelParams{Is8bpp: bpp8, FBWidth: width, FBHeight: height, ClipX: width - 1, ClipY: 2*height - 1, ScaleShift: cfg.shift, DIE: cfg.die, DILOdd: cfg.dil}
				x, y := int32(rng.Intn(width)), int32(rng.Intn(height))
				if cfg.die != 0 {
					y = int32(rng.Intn(2 * height))
					if (uint32(y)>>cfg.shift^cfg.dil)&1 != 0 {
						y ^= 1 << cfg.shift
					}
				}
				index := uint32(PhysicalRow(&base, y)*width + x)
				fbBytes := uint32(width * height * 2)
				store := make(compute.VDP1FB, 2*fbBytes)
				rounds := make(compute.VDP1FB, 2*fbBytes)
				mainStart, sideStart := uint32(rng.Intn(0x10000)), uint32(rng.Intn(0x10000))
				if rng.Intn(2) == 0 {
					sideStart = mainStart
				}
				for _, fb := range []compute.VDP1FB{store, rounds} {
					if bpp8 {
						fb.PutU8(index, uint8(mainStart))
						fb.PutU8(fbBytes+index, uint8(sideStart))
					} else {
						fb.PutU16BE(index*2, uint16(mainStart))
						fb.PutU16BE(fbBytes+index*2, uint16(sideStart))
					}
				}
				rs := &compute.RoundState{
					Stamps: make(compute.OrderStamps, stampWords),
					Heads:  make(compute.FragmentHeads, width*height),
					Pool:   make(compute.FragmentPool, 1024),
				}
				meshOps := new(compute.MeshOps)
				resolve := SideResolveParams{FBWidth: width, ScaleShift: cfg.shift, DIE: cfg.die, DILOdd: cfg.dil}
				var ops []PixelParams
				var vals [][2]uint32
				for i := range 1 + rng.Intn(8) {
					p := base
					p.CC, p.MSBOn, p.Mesh = uint32(rng.Intn(8)), uint32(rng.Intn(4)/3), uint32(rng.Intn(2))
					if bpp8 || p.MSBOn != 0 {
						p.CC = 0
					}
					if bpp8 {
						p.MSBOn = 0
					}
					if p.Mesh != 0 {
						meshOps[i>>5] |= 1 << (i & 31)
					}
					ops = append(ops, p)
					vals = append(vals, [2]uint32{uint32(rng.Intn(0x10000)), uint32(rng.Intn(0x8000))})
				}
				for i, p := range ops {
					q := sideParams(p, PassStore)
					PutDot(&Buffers{FB: store}, &q, x, y, vals[i][0], vals[i][1], 0, &DotValues{})
				}
				for first := 0; first < len(ops); {
					end := min(first+1+rng.Intn(4), len(ops))
					for h := range rs.Heads {
						ClearLists(rs, uint32(h))
					}
					for _, pass := range []uint32{PassTag, PassWrite} {
						for i := first; i < end; i++ {
							q := sideParams(ops[i], pass)
							PutDot(&Buffers{FB: rounds, Round: rs}, &q, x, y, vals[i][0], vals[i][1], LineKey(uint32(i), 0), &DotValues{})
						}
					}
					if !bpp8 {
						before := rs.Stamps[index+stampWords/2] <= rs.Stamps[index]
						ResolveSide(rounds, nil, nil, nil, rs, nil, meshOps, &resolve, index)
						if rs.Heads[index] != 0 {
							if before {
								walks[0]++
							} else {
								walks[1]++
							}
						}
					}
					first = end
				}
				if !bytes.Equal(rounds, store) {
					t.Fatalf("%+v 8bpp %t sequence %d (%d,%d) %+v %v: the rounds end at main %#04x side %#04x, the store pass at main %#04x side %#04x", cfg, bpp8, seq, x, y, ops, vals,
						rounds.U16BE(index*2), rounds.U16BE(fbBytes+index*2), store.U16BE(index*2), store.U16BE(fbBytes+index*2))
				}
			}
		}
	}
	if walks[0] == 0 || walks[1] == 0 {
		t.Fatalf("resolves with the mesh stamp at or below the order stamp %d, above it %d: both must occur", walks[0], walks[1])
	}
}

// TestFragmentIsMesh holds the mesh-op table's lookup to the ordinal a
// fragment key carries (LineKey): the bit of the key's op, whatever its
// line, and no other op's.
func TestFragmentIsMesh(t *testing.T) {
	ops := new(compute.MeshOps)
	for _, o := range []uint32{0, 31, 32, 1000, 1<<16 - 1} {
		ops[o>>5] |= 1 << (o & 31)
	}
	for _, o := range []uint32{0, 1, 30, 31, 32, 33, 999, 1000, 1001, 1<<16 - 2, 1<<16 - 1} {
		want := o == 0 || o == 31 || o == 32 || o == 1000 || o == 1<<16-1
		for _, line := range []int32{0, 5, 1<<16 - 1} {
			if got := fragmentIsMesh(ops, LineKey(o, line)); got != want {
				t.Fatalf("ordinal %d line %d: mesh %v, want %v", o, line, got, want)
			}
		}
	}
}

// allZero reports whether every byte of b is zero.
func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

// TestEraseRowsSide checks that an erase with Side set writes the same
// bytes into the side samples as into the main samples, in both pixel
// sizes, and that one without Side leaves the upper half alone.
func TestEraseRowsSide(t *testing.T) {
	for _, bpp8 := range []bool{false, true} {
		width := int32(512)
		if bpp8 {
			width = 1024
		}
		op := eraseOp(width, bpp8, 3, 4, 40, 30, 0xA5C3)
		single := make(compute.VDP1FB, compute.VDP1FBSize)
		EraseRows(single, &op, 0, OpLines(&op))
		doubled := make(compute.VDP1FB, 2*compute.VDP1FBSize)
		EraseRows(doubled, &op, 0, OpLines(&op))
		if !bytes.Equal(doubled[:compute.VDP1FBSize], single) || !allZero(doubled[compute.VDP1FBSize:]) {
			t.Fatalf("8bpp %t: an erase without Side wrote the upper half or differs", bpp8)
		}
		op.Pixel.Side = 1
		clear(doubled)
		EraseRows(doubled, &op, 0, OpLines(&op))
		if !bytes.Equal(doubled[:compute.VDP1FBSize], single) || !bytes.Equal(doubled[compute.VDP1FBSize:], single) {
			t.Fatalf("8bpp %t: an erase with Side does not write both halves as the single erase", bpp8)
		}
	}
}

// TestCopyFBPagesSide checks that a page copy with Side set writes
// every byte into the side samples at the same offset as into the main
// samples, at native and at scale, in both layouts and pixel sizes,
// and that one without Side leaves the upper half alone.
func TestCopyFBPagesSide(t *testing.T) {
	writes := FBWrites{Store: new(compute.VDP1PageStore), Masks: new(compute.MaskStore), Table: new(compute.PageTable)}
	rng := rand.New(rand.NewSource(3))
	pages := []uint32{0, 5, 63}
	for slot, page := range pages {
		writes.Table[slot] = page
		for b := range compute.PageBytes {
			writes.Store[slot*compute.PageBytes+b] = byte(rng.Intn(256))
			if rng.Intn(3) != 0 {
				writes.Masks[slot*(compute.PageBytes/32)+b/32] |= 1 << (b & 31)
			}
		}
	}
	n := uint32(len(pages) * compute.PageBytes)
	for shift := uint32(0); shift <= 2; shift++ {
		for doubledRows := uint32(0); doubledRows <= 1; doubledRows++ {
			for _, bpp8 := range []bool{false, true} {
				width := uint32(512)
				if bpp8 {
					width = 1024
				}
				p := PageCopyParams{ScaleShift: shift, FBWidth: width, Doubled: doubledRows, Is8bpp: bpp8}
				size := compute.VDP1FBSize << (2*shift + doubledRows)
				single := make(compute.VDP1FB, size)
				doubled := make(compute.VDP1FB, 2*size)
				for i := range n {
					CopyFBPages(single, &writes, &p, i)
					CopyFBPages(doubled, &writes, &p, i)
				}
				if !bytes.Equal(doubled[:size], single) || !allZero(doubled[size:]) {
					t.Fatalf("shift %d doubled %d 8bpp %t: a copy without Side wrote the upper half or differs", shift, doubledRows, bpp8)
				}
				clear(doubled)
				p.Side = 1
				for i := range n {
					CopyFBPages(doubled, &writes, &p, i)
				}
				if !bytes.Equal(doubled[:size], single) || !bytes.Equal(doubled[size:], single) {
					t.Fatalf("shift %d doubled %d 8bpp %t: a copy with Side does not write both halves as the single copy", shift, doubledRows, bpp8)
				}
			}
		}
	}
}
