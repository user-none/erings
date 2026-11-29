// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import "github.com/user-none/erings/core/compute"

// PaletteParams carries the CRAM mode (RAMCTL bits 13:12) for a
// palette build, and whether the build spreads the 5-bit colors of
// modes 0 and 1 over the full 8-bit range (expanded color).
type PaletteParams struct {
	Mode        uint32
	ExpandColor bool
}

// PaletteMask returns the entry index mask for a CRAM mode: 2048
// entries in mode 1, 1024 otherwise.
func PaletteMask(mode uint32) uint32 {
	if mode == 1 {
		return 2047
	}
	return 1023
}

// PaletteEntry decodes CRAM entry i for the mode into a palette word:
// bit 31 the color calculation bit and bits 23:0 the decoded color
// (Figure 3.9). In modes 0 and 1 an entry is 15-bit color data with
// the color calculation bit in bit 15; in modes 2 and 3 it is 24-bit
// color data with the bit in bit 31, the same layout as the palette
// word. With ExpandColor set, the color of modes 0 and 1 is expanded
// (ExpandColor), the color calculation bit kept.
func PaletteEntry(cram *compute.CRAM, p *PaletteParams, i uint32) uint32 {
	mode := p.Mode
	i &= PaletteMask(mode)
	if mode <= 1 {
		val := uint32(cram.U16BE(i * 2))
		rgb := RGB555To888(val)
		if p.ExpandColor {
			rgb = ExpandColor(rgb)
		}
		return val&0x8000<<16 | rgb
	}
	val := uint32(cram.U16BE(i*4))<<16 | uint32(cram.U16BE(i*4+2))
	return val & (0x80000000 | ColorMask)
}

// BuildPalette writes palette entry i. Entry point: one thread per
// entry.
func BuildPalette(cram *compute.CRAM, pal *compute.Palette, p *PaletteParams, i uint32) {
	pal[i] = PaletteEntry(cram, p, i)
}

// PaletteColor reads the color for a CRAM address in the mode: the
// decoded color and the color calculation bit.
func PaletteColor(pal *compute.Palette, mode uint32, addr uint32) (rgb uint32, cc bool) {
	e := pal[addr&PaletteMask(mode)]
	return e & ColorMask, e&0x80000000 != 0
}
