// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

import "github.com/user-none/erings/core/compute"

// Expanded color's VDP1 side. A color calculation op drawn by an
// enhanced renderer with expanded color on (PixelParams.Wide) stores
// each pixel as the hardware does and, beside it, the pixel's color at
// 8 bits per channel in the half's color plane, with a tag naming the
// 16-bit pixel the color was calculated for and the count of the
// pixel's erase group then (compute.VDP1WideColors, VDP1WideTags). A
// pixel's 8-bit color is valid while its tag matches the pixel's value
// and its group's count, and the pixel is read as its own 5-bit color
// otherwise.
//
// An erase rectangle covers whole groups of 8 pixels on each line in
// the 16-bit modes and 16 in the 8-bit modes (VDP1 manual Sec 4.4,
// erase/write coordinates), 16 bytes of a line either way, so an erase
// group is 16 bytes of a native line of the half, and every erase adds
// 1 to the count of each group it covers. A tag written before an
// erase of its group then no longer matches, even where the erase
// wrote the tagged value.

// EraseGroupBytes is the bytes of a native line an erase group covers.
const EraseGroupBytes = 16

// EraseGroup is the erase group of the pixel at native column col of
// native row row of a half whose native rows are width pixels of
// pixBytes bytes each: its byte offset in the half's native layout
// over the group's bytes.
func EraseGroup(row, col, width, pixBytes uint32) uint32 {
	return (row*width + col) * pixBytes / EraseGroupBytes
}

// EraseCountParams is the rectangle of an erase in erase groups:
// groups Group0 through Group0 + Groups - 1 of native rows Row0 on,
// RowGroups groups to a native row.
type EraseCountParams struct {
	Group0    uint32
	Groups    uint32
	Row0      uint32
	RowGroups uint32
}

// ExpandPixel is the 8-bit color of a 16-bit RGB pixel (bits 14:10
// blue, 9:5 green, 4:0 red), each 5-bit channel c spread over the full
// range as c<<3 | c>>2, packed as a decoded color (bits 23:16 blue,
// 15:8 green, 7:0 red). It is the VDP2 package's range expansion of
// the same data (screen.ExpandColor of screen.RGB555To888): the
// compute packages cannot share a function, and an agreement test
// holds the two together.
func ExpandPixel(pixel uint32) uint32 {
	c := (pixel&0x1F)<<3 | (pixel>>5&0x1F)<<11 | (pixel>>10&0x1F)<<19
	return c | (c>>5)&0x070707
}

// wideTag is the tag of a color calculated for the 16-bit pixel at a
// count of its erase group (compute.VDP1WideTags): the pixel in bits
// 15:0, the count's low 16 bits above it.
func wideTag(pixel, count uint32) uint32 {
	return pixel&0xFFFF | count<<16
}

// WideTagMatches reports whether a pixel's tag names the pixel's
// current 16-bit value and its erase group's current count, so its
// 8-bit color is valid. The count is compared in its low 16 bits, so a
// tag from exactly 2^16 erases of its group earlier matches a pixel
// holding the same value. A zero tag never matches a pixel with the
// MSB set, so a new plane needs no valid bit. It is the one
// comparison the stores and resolves read; the VDP2 package's copy for
// the composite is held to it by an agreement test.
func WideTagMatches(tag, pixel, count uint32) bool {
	return tag == wideTag(pixel, count)
}

// wideColorOf is the 8-bit color of the 16-bit pixel at plane word w
// of group count count: the plane's color when the tag matches, the
// pixel's own 5-bit color expanded otherwise.
func wideColorOf(colors compute.VDP1WideColors, tags compute.VDP1WideTags, w, pixel, count uint32) uint32 {
	if WideTagMatches(tags[w], pixel, count) {
		return colors[w] & 0xFFFFFF
	}
	return ExpandPixel(pixel)
}

// halveColor halves each channel of a decoded color.
func halveColor(c uint32) uint32 {
	return c >> 1 & 0x7F7F7F
}

// clamp8 limits a channel to the 8-bit range.
func clamp8(v int32) uint32 {
	if v < 0 {
		return 0
	}
	if v > 0xFF {
		return 0xFF
	}
	return uint32(v)
}

// CombineWide is the 8-bit color of a color calculation in mode cc,
// the mode ApplyColorCalc applies to the 16-bit pixel, decoded as it
// decodes it: the source the pixel's 5-bit channels expanded, the
// destination dstColor, the 8-bit color of the destination pixel dst,
// and the Gouraud value gouraudWide, packed as a decoded color, whose
// 128 is no change (VDP1 manual Table 5.3, table value 0x10). Shadow
// halves the destination, the source and Gouraud unused. The Gouraud
// modes add g - 128 to each channel, clamped, before the mode's other
// part: half luminance halves the source, and half transparency
// averages it with the destination when dst has the MSB set, as the
// hardware's rule reads the destination, and keeps it otherwise.
func CombineWide(cc, dst, dstColor, pixel, gouraudWide uint32) uint32 {
	if cc&3 == 1 {
		return halveColor(dstColor)
	}
	src := ExpandPixel(pixel)
	if cc >= 4 {
		r := clamp8(int32(src&0xFF) + int32(gouraudWide&0xFF) - 128)
		g := clamp8(int32(src>>8&0xFF) + int32(gouraudWide>>8&0xFF) - 128)
		b := clamp8(int32(src>>16&0xFF) + int32(gouraudWide>>16&0xFF) - 128)
		src = b<<16 | g<<8 | r
	}
	switch cc & 3 {
	case 2:
		return halveColor(src)
	case 3:
		if dst&0x8000 != 0 {
			return halveColor(src) + halveColor(dstColor) + src&dstColor&0x010101
		}
	}
	return src
}

// WideResolveParams is the frame buffer geometry of a round of wide
// ops, from which ResolveWide finds each pixel's erase group: the
// frame buffer's width in pixels at the scale and the scale shift.
type WideResolveParams struct {
	FBWidth    int32
	ScaleShift uint32
}

// ResolveWide is Resolve for a round of wide ops: it applies the
// pixel's fragments in draw order as Resolve does, and carries its
// 8-bit color through them (CombineWide), from the color its tag
// validates against its erase group's count or the pixel expanded,
// with each fragment's 8-bit Gouraud value from frags. It writes the
// pixel, and its color and tag when the result has the MSB set. The
// round holds no mesh op's fragment, so the mesh-op table, bound for
// the shared walk, is not read for a skip. Entry point: one thread per
// 16-bit pixel.
func ResolveWide(fb compute.VDP1FB, colors compute.VDP1WideColors, tags compute.VDP1WideTags, counts compute.VDP1WideEraseCounts, rs *compute.RoundState, frags compute.VDP1WideFragments, meshOps *compute.MeshOps, p *WideResolveParams, i uint32) {
	head := rs.Heads[i]
	if head == 0 || p.FBWidth <= 0 {
		return
	}
	width, shift := uint32(p.FBWidth), p.ScaleShift
	dst := uint32(fb.U16BE(i * 2))
	count := counts[EraseGroup(i/width>>shift, i%width>>shift, width>>shift, 2)]
	color := wideColorOf(colors, tags, i, dst, count)
	out, color, applied, _ := resolveWalk(rs, meshOps, frags, head, FragmentCap(uint32(len(rs.Pool))), rs.Stamps[i], dst, color, false, true)
	if applied {
		putResolved(fb, colors, tags, i*2, i, out, color, count, true)
	}
}

// putResolved stores a resolved pixel out at byte offset off of the
// frame buffer and, in a wide round (wide) when out has the MSB set, its
// 8-bit color and its tag at plane word w, the tag naming out at its
// erase group's count count.
func putResolved(fb compute.VDP1FB, colors compute.VDP1WideColors, tags compute.VDP1WideTags, off, w, out, color, count uint32, wide bool) {
	fb.PutU16BE(off, uint16(out))
	if wide && out&0x8000 != 0 {
		colors[w] = color
		tags[w] = wideTag(out, count)
	}
}

// AdvanceEraseCounts adds 1 to the count of group i of the erase's
// rectangle, the groups taken row by row. Entry point: one thread per
// group the rectangle covers.
func AdvanceEraseCounts(counts compute.VDP1WideEraseCounts, p *EraseCountParams, i uint32) {
	if p.Groups == 0 {
		return
	}
	counts[(p.Row0+i/p.Groups)*p.RowGroups+p.Group0+i%p.Groups]++
}
