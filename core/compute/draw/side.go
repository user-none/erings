// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

import "github.com/user-none/erings/core/compute"

// The pixel write and the resolve of ops drawn with side samples (mesh
// transparency). The frame buffer holds each pixel's main sample in
// its lower half and its side sample at the same offset in its upper
// half. The main sample is what the pixel holds on hardware, the side
// sample what a pixel of the opposite mesh parity holds there: a mesh
// draws the pixels of even mesh parity (Admits), so at each pixel the
// mesh sample, the one a mesh writes, is the main sample where the
// pixel's mesh parity is even and the side sample where it is odd, and
// the other is the plain sample. Such an op has Side set, which gives
// it a nonzero route (pixelRoute), and SideMesh set when it is a mesh.

// MeshParity is the mesh parity, 0 or 1, of the pixel at column x of
// physical row row: the native column plus the native row, the
// position shifted right by the scale shift. Under double interlace
// on a native half the physical row is half the logical one, and the
// logical rows drawn all have the drawn field's parity (DILOdd), which
// takes the native row's place (Admits). It is the one definition the
// pixel write and the resolve read.
func MeshParity(x, row int32, shift, die, dilOdd uint32) uint32 {
	if die != 0 {
		return (uint32(x)>>shift + dilOdd) & 1
	}
	return (uint32(x)>>shift + uint32(row)>>shift) & 1
}

// sampleBases is the byte offsets of the samples of a pixel of mesh
// parity parity in a frame buffer whose side samples start at side:
// the mesh sample's and the plain sample's.
func sampleBases(parity, side uint32) (mesh, plain uint32) {
	if parity == 0 {
		return 0, side
	}
	return side, 0
}

// putDotSide is the pixel write of an op drawn with side samples, in
// every pass. A mesh dot (SideMesh) applies to the pixel's mesh
// sample alone, and any other dot to both samples, each against its
// own destination.
//
// The store pass applies the dot at once. In the tag and write passes
// a destination-reading dot is a fragment, as without side samples;
// whether its op is a mesh is in the mesh-op table (ResolveSide). For
// a replace-class dot the order stamp holds the key of the pixel's
// last non-mesh dot and the mesh stamp, at the same index in the upper
// half of the stamps, the key of its last mesh dot: the tag pass
// raises the one of its kind, one raise per dot. The write pass stores
// a non-mesh dot whose key the order stamp holds into the plain
// sample, and into the mesh sample too when the mesh stamp is below
// its key, and a mesh dot whose key the mesh stamp holds into the mesh
// sample when the order stamp is below its key. Keys are distinct, so
// one dot stores each sample.
func putDotSide(b *Buffers, p *PixelParams, x, y int32, pixel, gouraud, key uint32, dv *DotValues) {
	if !Admits(p, x, y) {
		return
	}
	row := PhysicalRow(p, y)
	index := uint32(row*p.FBWidth + x)
	meshBase, plainBase := sampleBases(MeshParity(x, row, p.ScaleShift, p.DIE, p.DILOdd), uint32(len(b.FB))/2)
	mesh := p.SideMesh != 0
	pass := p.Pass
	// The samples the dot is stored into: count of them, first then
	// second. They are stored from one call of storeDot, so the
	// emitted shader holds one copy of the color calculation.
	first, second, count := meshBase, plainBase, uint32(0)
	if pass == PassStore {
		count = 1
		if !mesh {
			count = 2
		}
	} else {
		if ReadsDestination(p) {
			if pass == PassTag {
				appendFragment(b, p, index, key, pixel, gouraud, dv)
			}
			return
		}
		meshIndex := index + uint32(len(b.Round.Stamps))/2
		if pass == PassTag {
			if mesh {
				b.Round.Stamps.Raise(meshIndex, key)
			} else {
				b.Round.Stamps.Raise(index, key)
			}
			return
		}
		if mesh {
			if b.Round.Stamps[meshIndex] == key && b.Round.Stamps[index] < key {
				count = 1
			}
		} else if b.Round.Stamps[index] == key {
			first, second, count = plainBase, meshBase, 1
			if b.Round.Stamps[meshIndex] < key {
				count = 2
			}
		}
	}
	for s := range count {
		base := first
		if s == 1 {
			base = second
		}
		storeDot(b, p, index, base, pixel, gouraud, dv)
	}
}

// SideResolveParams is the frame buffer geometry of a round of ops
// drawn with side samples, from which ResolveSide finds each pixel's
// mesh parity and erase group: the frame buffer's width in pixels at
// the scale, the scale shift, and the double interlace gate and drawn
// field parity, as the round's ops carry them (PixelParams), and Wide,
// 1 when the round's ops are wide (expanded color), whose resolve
// carries each sample's 8-bit color.
type SideResolveParams struct {
	FBWidth    int32
	ScaleShift uint32
	DIE        uint32
	DILOdd     uint32
	Wide       uint32
}

// ResolveSide is Resolve for a round of ops drawn with side samples:
// the stamps hold the order stamps in their lower half, the key of
// each pixel's last non-mesh replace-class dot, and the mesh stamps in
// their upper half, the key of its last mesh one, and the mesh-op
// table marks the ops that are meshes by the ordinal in a fragment's
// key (LineKey). The pixel's mesh sample takes the fragments keyed
// above both stamps, mesh or not, and its plain sample the non-mesh
// fragments keyed above the order stamp, each in draw order through
// its mode's color calculation against its own sample. When the two
// samples start equal, the mesh stamp is not above the order stamp,
// and no fragment applied to the mesh sample is a mesh, the plain
// sample takes the same fragments and ends equal, so one walk serves
// both. With Wide set each sample's walk also carries its 8-bit color
// (CombineWide), starting from the color its tag validates or its pixel
// expanded, and a sample left with the MSB set stores its color and
// tag; the one walk then also requires the samples' colors to start
// equal, since a mesh dot can leave equal samples over different
// colors. Entry point: one thread per 16-bit pixel.
func ResolveSide(fb compute.VDP1FB, colors compute.VDP1WideColors, tags compute.VDP1WideTags, counts compute.VDP1WideEraseCounts, rs *compute.RoundState, frags compute.VDP1WideFragments, meshOps *compute.MeshOps, p *SideResolveParams, i uint32) {
	head := rs.Heads[i]
	if head == 0 || p.FBWidth <= 0 {
		return
	}
	order := rs.Stamps[i]
	meshStamp := rs.Stamps[i+uint32(len(rs.Stamps))/2]
	x, row := int32(i%uint32(p.FBWidth)), int32(i/uint32(p.FBWidth))
	meshBase, plainBase := sampleBases(MeshParity(x, row, p.ScaleShift, p.DIE, p.DILOdd), uint32(len(fb))/2)
	limit := FragmentCap(uint32(len(rs.Pool)))
	meshStart := uint32(fb.U16BE(meshBase + i*2))
	plainStart := uint32(fb.U16BE(plainBase + i*2))
	wide := p.Wide != 0
	meshWord, plainWord := meshBase/2+i, plainBase/2+i
	count, meshColor, plainColor := uint32(0), uint32(0), uint32(0)
	if wide {
		shift := p.ScaleShift
		count = counts[EraseGroup(uint32(row)>>shift, uint32(x)>>shift, uint32(p.FBWidth)>>shift, 2)]
		meshColor = wideColorOf(colors, tags, meshWord, meshStart, count)
		plainColor = wideColorOf(colors, tags, plainWord, plainStart, count)
	}
	out, color, applied, meshApplied := resolveWalk(rs, meshOps, frags, head, limit, max(order, meshStamp), meshStart, meshColor, false, wide)
	if applied {
		putResolved(fb, colors, tags, meshBase+i*2, meshWord, out, color, count, wide)
	}
	if plainStart == meshStart && plainColor == meshColor && meshStamp <= order && !meshApplied {
		if applied {
			putResolved(fb, colors, tags, plainBase+i*2, plainWord, out, color, count, wide)
		}
		return
	}
	out, color, applied, _ = resolveWalk(rs, meshOps, frags, head, limit, order, plainStart, plainColor, true, wide)
	if applied {
		putResolved(fb, colors, tags, plainBase+i*2, plainWord, out, color, count, wide)
	}
}

// fragmentIsMesh reports whether the fragment keyed key is a mesh op's:
// the table's bit for the op ordinal above the key's line (LineKey).
func fragmentIsMesh(meshOps *compute.MeshOps, key uint32) bool {
	ordinal := key>>16 - 1
	return meshOps[ordinal>>5&(compute.MeshOpsWords-1)]>>(ordinal&31)&1 != 0
}

// resolveWalk applies the fragments of the list from head keyed above
// last to dst in draw order, each smallest key next, as Resolve does,
// a mesh op's fragments skipped when skipMesh is set. With wide set it
// carries the 8-bit color too, from color, each fragment that stores
// applied through CombineWide with the fragment's 8-bit Gouraud value
// from frags. It returns the value, its 8-bit color, whether any
// fragment applied, and whether a mesh op's fragment applied.
func resolveWalk(rs *compute.RoundState, meshOps *compute.MeshOps, frags compute.VDP1WideFragments, head, limit, last, dst, color uint32, skipMesh, wide bool) (out, outColor uint32, applied, meshApplied bool) {
	out, outColor = dst, color
	for {
		best := uint32(0xFFFFFFFF)
		bestSlot := uint32(0)
		steps := uint32(0)
		for s := head; s != 0 && steps < limit; s = rs.Pool[s+2] {
			k := rs.Pool[s]
			if k > last && k < best && !(skipMesh && fragmentIsMesh(meshOps, k)) {
				best = k
				bestSlot = s
			}
			steps++
		}
		if bestSlot == 0 {
			return out, outColor, applied, meshApplied
		}
		v := rs.Pool[bestSlot+1]
		cc := rs.Pool[bestSlot+3]
		if r := ApplyColorCalc(cc, out, v&0xFFFF, v>>16); r != NoStore {
			if wide {
				outColor = CombineWide(cc, out, outColor, v&0xFFFF, frags[bestSlot/FragmentWords])
			}
			out = r
		}
		applied = true
		meshApplied = meshApplied || fragmentIsMesh(meshOps, best)
		last = best
	}
}
