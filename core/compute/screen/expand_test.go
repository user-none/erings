// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import (
	"testing"

	"github.com/user-none/erings/core/compute"
)

// TestExpandColor checks the range expansion for all 32 levels of each
// channel: level c becomes c<<3 | c>>2, so 0 stays 0 and 31 becomes
// 255, the other channels stay 0, and the bits above 23 are kept.
func TestExpandColor(t *testing.T) {
	for c := uint32(0); c < 32; c++ {
		want := c<<3 | c>>2
		for ch := uint32(0); ch < 3; ch++ {
			x := RGB555To888(c<<(5*ch)) | 0x80000000
			got := ExpandColor(x)
			if got&0xFF000000 != 0x80000000 {
				t.Fatalf("level %d channel %d: flags %#08x", c, ch, got)
			}
			if v := got >> (8 * ch) & 0xFF; v != want {
				t.Fatalf("level %d channel %d: %d, want %d", c, ch, v, want)
			}
			if got&ColorMask&^(0xFF<<(8*ch)) != 0 {
				t.Fatalf("level %d channel %d: other channels set %#06x", c, ch, got&ColorMask)
			}
		}
	}
	if got := ExpandColor(RGB555To888(0x7FFF)); got != 0xFFFFFF {
		t.Fatalf("white %#06x, want 0xFFFFFF", got)
	}
}

// TestPaletteEntryExpandColor checks the palette build's expansion:
// modes 0 and 1 expand the 5-bit color with the flag set and keep the
// color calculation bit, and leave it as RGB555To888 gives it with the
// flag clear. Mode 2 is 8-bit data and is the same either way.
func TestPaletteEntryExpandColor(t *testing.T) {
	cram := new(compute.CRAM)
	const entry5 = 0x8000 | 0x1F<<10 | 0x10<<5 | 0x03 // CC set, B 31, G 16, R 3
	cram[5*2], cram[5*2+1] = entry5>>8, entry5&0xFF
	cram.PutU32BE(7*4, 0x81AA<<16|0xBBCC)
	for _, mode := range []uint32{0, 1} {
		plain := PaletteEntry(cram, &PaletteParams{Mode: mode}, 5)
		if plain != 0x80000000|RGB555To888(0x1F<<10|0x10<<5|0x03) {
			t.Fatalf("mode %d flag clear: %#08x", mode, plain)
		}
		got := PaletteEntry(cram, &PaletteParams{Mode: mode, ExpandColor: true}, 5)
		if want := uint32(0x80000000 | PackColor(3<<3|3>>2, 16<<3|16>>2, 31<<3|31>>2)); got != want {
			t.Fatalf("mode %d flag set: %#08x, want %#08x", mode, got, want)
		}
		pal := new(compute.Palette)
		BuildPalette(cram, pal, &PaletteParams{Mode: mode, ExpandColor: true}, 5)
		if pal[5] != got {
			t.Fatalf("mode %d build: %#08x, want %#08x", mode, pal[5], got)
		}
	}
	for _, expand := range []bool{false, true} {
		if got := PaletteEntry(cram, &PaletteParams{Mode: 2, ExpandColor: expand}, 7); got != 0x80AABBCC {
			t.Fatalf("mode 2 flag %v: %#08x, want 0x80AABBCC", expand, got)
		}
	}
}

// TestGradationExpandedInputs checks that the gradation over expanded
// inputs reaches values its 5-bit inputs cannot: the blur of three
// RGB555To888 colors is (8a + 8b + 16c) / 4, always even, while the
// blur of the same colors expanded can be odd.
func TestGradationExpandedInputs(t *testing.T) {
	const width = 8
	for _, expand := range []bool{false, true} {
		buf := make(compute.Layer, 2*width)
		for x := range width {
			c := RGB555To888(0x7FFF)
			if expand {
				c = ExpandColor(c)
			}
			buf[width+x] = 3<<24 | c
		}
		p := GradationParams{Y: 1, Width: width, Step: 1}
		GradationSpan(buf, &p, &GradationState{}, 0, width)
		odd := false
		for x := range width {
			if ColorR(buf[width+x])&1 != 0 {
				odd = true
			}
		}
		if odd != expand {
			t.Fatalf("expand %v: odd red reached %v, row %#08x", expand, odd, buf[width:])
		}
	}
}
