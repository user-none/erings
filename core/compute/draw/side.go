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
// the other is the plain sample. Such an op runs in a side pass, and
// SideMesh is set when it is a mesh.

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
// every side pass. A mesh dot (SideMesh) applies to the pixel's mesh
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
func putDotSide(fb compute.VDP1FB, rs *compute.RoundState, p *PixelParams, x, y int32, pixel, gouraud, key uint32) {
	if !Admits(p, x, y) {
		return
	}
	row := PhysicalRow(p, y)
	index := uint32(row*p.FBWidth + x)
	meshBase, plainBase := sampleBases(MeshParity(x, row, p.ScaleShift, p.DIE, p.DILOdd), uint32(len(fb))/2)
	mesh := p.SideMesh != 0
	pass := p.Pass - PassStoreSide
	// The samples the dot is stored into: count of them, first then
	// second. They are stored from one call of storeSample, so the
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
				appendFragment(rs, index, key, pixel, gouraud, p.CC)
			}
			return
		}
		meshIndex := index + uint32(len(rs.Stamps))/2
		if pass == PassTag {
			if mesh {
				rs.Stamps.Raise(meshIndex, key)
			} else {
				rs.Stamps.Raise(index, key)
			}
			return
		}
		if mesh {
			if rs.Stamps[meshIndex] == key && rs.Stamps[index] < key {
				count = 1
			}
		} else if rs.Stamps[index] == key {
			first, second, count = plainBase, meshBase, 1
			if rs.Stamps[meshIndex] < key {
				count = 2
			}
		}
	}
	for s := range count {
		base := first
		if s == 1 {
			base = second
		}
		storeSample(fb, p, index, base, pixel, gouraud)
	}
}

// storeSample applies the dot to the sample of pixel index whose
// samples start at byte base of the frame buffer: the destination read
// when the mode reads it, Combine, and a byte store in an 8-bit frame
// buffer or a word store otherwise, nothing for NoStore.
func storeSample(fb compute.VDP1FB, p *PixelParams, index, base, pixel, gouraud uint32) {
	dst := uint32(0)
	if ReadsDestination(p) {
		dst = uint32(fb.U16BE(base + index*2))
	}
	out := Combine(p, dst, pixel, gouraud)
	if out == NoStore {
		return
	}
	if p.Is8bpp {
		fb.PutU8(base+index, uint8(out))
		return
	}
	fb.PutU16BE(base+index*2, uint16(out))
}

// SideResolveParams is the frame buffer geometry of a round of ops
// drawn with side samples, from which ResolveSide finds each pixel's
// mesh parity: the frame buffer's width in pixels at the scale, the
// scale shift, and the double interlace gate and drawn field parity,
// as the round's ops carry them (PixelParams).
type SideResolveParams struct {
	FBWidth    int32
	ScaleShift uint32
	DIE        uint32
	DILOdd     uint32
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
// both. Entry point: one thread per 16-bit pixel.
func ResolveSide(fb compute.VDP1FB, rs *compute.RoundState, meshOps *compute.MeshOps, p *SideResolveParams, i uint32) {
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
	out, applied, meshApplied := resolveWalk(rs, meshOps, head, limit, max(order, meshStamp), meshStart, false)
	if applied {
		fb.PutU16BE(meshBase+i*2, uint16(out))
	}
	if plainStart == meshStart && meshStamp <= order && !meshApplied {
		if applied {
			fb.PutU16BE(plainBase+i*2, uint16(out))
		}
		return
	}
	out, applied, _ = resolveWalk(rs, meshOps, head, limit, order, plainStart, true)
	if applied {
		fb.PutU16BE(plainBase+i*2, uint16(out))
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
// a mesh op's fragments skipped when skipMesh is set. It returns the
// value, whether any fragment applied, and whether a mesh op's
// fragment applied.
func resolveWalk(rs *compute.RoundState, meshOps *compute.MeshOps, head, limit, last, dst uint32, skipMesh bool) (out uint32, applied, meshApplied bool) {
	out = dst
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
			return out, applied, meshApplied
		}
		v := rs.Pool[bestSlot+1]
		if r := ApplyColorCalc(rs.Pool[bestSlot+3], out, v&0xFFFF, v>>16); r != NoStore {
			out = r
		}
		applied = true
		meshApplied = meshApplied || fragmentIsMesh(meshOps, best)
		last = best
	}
}
