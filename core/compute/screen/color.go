// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

// A decoded color is the VDP2's 24-bit color data layout (VDP2 manual
// Sec 3.4 Figure 3.9 and Sec 4 Figure 4.6): bits 23:16 blue, 15:8
// green, and 7:0 red. The bits above 23 are free for the flags of the
// word the color is packed into.

// ColorMask selects a decoded color's channel bits.
const ColorMask = 0xFFFFFF

// RGB555To888 expands 15-bit color data (bit 15 ignored, bits 14:10
// blue, 9:5 green, 4:0 red) to a decoded color. Each channel's 5 bits
// become the upper 5 bits of its 8 and the lower 3 bits are 0 (VDP2
// manual Sec 3.4, "a 0 will be added to the lowest 3 bits"; Sec 4 RGB
// Format Dot Data; Figure 7.5).
func RGB555To888(val uint32) uint32 {
	return PackColor((val&0x1F)<<3, (val>>5&0x1F)<<3, (val>>10&0x1F)<<3)
}

// ExpandColor spreads a decoded color whose channels came from 5-bit
// data (RGB555To888) over the full 8-bit range: each channel c becomes
// c<<3 | c>>2 of its 5 bits, so 0 stays 0 and 31 becomes 255. Bits 2:0,
// 10:8, and 18:16 of x>>5 are the top 3 bits of red, green, and blue,
// so each channel's low bits fill from its own top bits. The bits above
// 23 are left as they are.
func ExpandColor(x uint32) uint32 {
	return x | (x>>5)&0x070707
}

// EraseGroup is the VDP1 erase group (expanded color) of the pixel at
// native column col of native row row of a frame buffer half whose
// native rows are width pixels of pixBytes bytes each: its byte offset
// in the half's native layout over the 16 bytes of a line an erase
// group covers. It is the VDP1 draw package's rule (draw.EraseGroup):
// the compute packages cannot share a function, and an agreement test
// holds the two together.
func EraseGroup(row, col, width, pixBytes uint32) uint32 {
	return (row*width + col) * pixBytes / 16
}

// WideTagMatches reports whether a VDP1 pixel's tag (expanded color,
// compute.VDP1WideTags) names the pixel's current 16-bit value and its
// erase group's current count, the count in its low 16 bits, so its
// 8-bit color is valid. It is the VDP1 draw package's comparison
// (draw.WideTagMatches), held to it by an agreement test.
func WideTagMatches(tag, pixel, count uint32) bool {
	return tag == pixel&0xFFFF|count<<16
}

// ColorR, ColorG, and ColorB extract a decoded color's channels.
func ColorR(c uint32) uint32 { return c & 0xFF }
func ColorG(c uint32) uint32 { return c >> 8 & 0xFF }
func ColorB(c uint32) uint32 { return c >> 16 & 0xFF }

// PackColor packs 8-bit channels into a decoded color.
func PackColor(r, g, b uint32) uint32 {
	return b<<16 | g<<8 | r
}
