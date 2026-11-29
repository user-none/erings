// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import "testing"

// TestSpriteWideWordDirect holds a direct 16-bit read's plane word and
// erase group to its pixel: the word the pixel's byte offset over two,
// after the hi-res halving, and the group the row's GroupRow and the
// native column's, the same for the side samples a second composite
// reads half the buffer on. The 8-bit read and a column past the width
// take none.
func TestSpriteWideWordDirect(t *testing.T) {
	const shift, width = 1, 512 << 1
	nativeRow := uint32(37)
	row := SpriteRow{Mode: SpriteRead16, Width: width, Row: (nativeRow<<shift + 1) * width * 2, GroupRow: EraseGroup(nativeRow, 0, width>>shift, 2), Wide: 1}
	for _, halve := range []uint32{0, 1} {
		row.Halve = halve
		for _, x := range []int32{0, 1, 15, 16, 17, 33, 1023} {
			col := x >> halve
			w, g, ok := SpriteWideWord(&row, x, shift, 1<<14)
			if !ok {
				t.Fatalf("halve %d column %d: no word", halve, x)
			}
			if want := row.Row/2 + uint32(col); w != want {
				t.Fatalf("halve %d column %d: word %d, want %d", halve, x, w, want)
			}
			if want := EraseGroup(nativeRow, uint32(col)>>shift, width>>shift, 2); g != want {
				t.Fatalf("halve %d column %d: group %d, want %d", halve, x, g, want)
			}
			side := row
			side.Row += 4 * width * 256 << shift
			sw, sg, _ := SpriteWideWord(&side, x, shift, 1<<14)
			if sw != w+side.Row/2-row.Row/2 || sg != g {
				t.Fatalf("halve %d column %d: side word %d group %d, want %d and %d", halve, x, sw, sg, w+side.Row/2-row.Row/2, g)
			}
		}
	}
	row.Halve = 0
	if _, _, ok := SpriteWideWord(&row, width, shift, 1<<14); ok {
		t.Fatal("a column past the width took a word")
	}
	if _, _, ok := SpriteWideWord(&SpriteRow{Mode: SpriteRead8, Width: width}, 3, shift, 1<<14); ok {
		t.Fatal("the 8-bit read took a word")
	}
}

// TestSpriteWideWordRotated holds the rotated read's plane word and
// erase group at 2x to the pixel its coordinate lands on: the word its
// row times the width plus its column, the group from the native row
// and column, and a second composite's read of the side samples, its
// rows a half on, the same group.
func TestSpriteWideWordRotated(t *testing.T) {
	const shift = 1
	const width, height = 512 << shift, 256 << shift
	groups := uint32(512 * 256 * 2 / 16)
	r := SpriteRow{Mode: SpriteReadRotated, Width: width, Height: height, Shift: shift, Wide: 1,
		BaseX: 40 << 10, BaseY: 101 << 10, DX: 3 << 9, DY: 1 << 8}
	for _, x := range []int32{0, 1, 7, 100, 300} {
		sx := int32((r.BaseX + r.DX*int64(x)) >> 10)
		sy := int32((r.BaseY + r.DY*int64(x)) >> 10)
		w, g, ok := SpriteWideWord(&r, x, shift, groups)
		if !ok {
			t.Fatalf("column %d: no word", x)
		}
		if want := uint32(sy*width + sx); w != want {
			t.Fatalf("column %d: word %d, want %d", x, w, want)
		}
		if want := EraseGroup(uint32(sy)>>shift, uint32(sx)>>shift, width>>shift, 2); g != want {
			t.Fatalf("column %d: group %d, want %d", x, g, want)
		}
		side := r
		side.Parity += 256
		sw, sg, _ := SpriteWideWord(&side, x, shift, groups)
		if sw != w+256<<shift*width || sg != g {
			t.Fatalf("column %d: side word %d group %d, want %d and %d", x, sw, sg, w+256<<shift*width, g)
		}
	}
}
