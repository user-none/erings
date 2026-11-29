// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

import (
	"bytes"
	"testing"

	"github.com/user-none/erings/core/compute"
)

// wideBuffers is a frame buffer of width by height 16-bit pixels at
// the scale shift, with its side samples when side is set, and its
// expanded color buffers: planes a word per 16-bit pixel, erase counts
// a word per group of the native layout, and fragment colors.
func wideBuffers(width, height int32, shift uint32, side bool) *Buffers {
	pixels := int(width*height) << (2 * shift)
	if side {
		pixels *= 2
	}
	return &Buffers{
		FB:              make(compute.VDP1FB, 2*pixels),
		WideColors:      make(compute.VDP1WideColors, pixels),
		WideTags:        make(compute.VDP1WideTags, pixels),
		WideEraseCounts: make(compute.VDP1WideEraseCounts, int(width*height)*2/EraseGroupBytes),
	}
}

// widePixel is the pixel params of a 512 by 256 16-bit frame buffer at
// the scale shift, color calculation mode cc, wide.
func widePixel(cc, shift uint32, side bool) PixelParams {
	n := int32(1) << shift
	p := PixelParams{CC: cc, FBWidth: 512 * n, FBHeight: 256 * n, ClipX: 512*n - 1, ClipY: 256*n - 1, ScaleShift: shift, Wide: 1}
	if side {
		p.Side = 1
	}
	return p
}

// gouraudPolygon is a polygon 200 native rows tall in gray 16, its
// Gouraud table 0 at the top corners and 31 at the bottom ones, so
// each channel runs from 0 down to 255 at 8 bits, at the scale shift.
func gouraudPolygon(shift uint32, side bool) DrawOp {
	n := int32(1) << shift
	op := DrawOp{Kind: OpPolygon, Color: 0x8000 | 16<<10 | 16<<5 | 16, Pixel: widePixel(4, shift, side)}
	op.X = [4]int32{10 * n, 200 * n, 200 * n, 10 * n}
	op.Y = [4]int32{10 * n, 10 * n, 210 * n, 210 * n}
	op.Gouraud = [4]uint32{0, 0, 0x7FFF, 0x7FFF}
	return op
}

// wideLevels is the distinct red values of the valid 8-bit colors at
// the pixels index(k) for k in [0, n).
func wideLevels(b *Buffers, p *PixelParams, n int, index func(k int) uint32) int {
	seen := map[uint32]bool{}
	for k := range n {
		i := index(k)
		px := uint32(b.FB.U16BE(i * 2))
		if px&0x8000 == 0 || !WideTagMatches(b.WideTags[i], px, b.WideEraseCounts[wideGroup(p, i)]) {
			continue
		}
		seen[b.WideColors[i]&0xFF] = true
	}
	return len(seen)
}

// TestWideGouraudPolygon draws a Gouraud polygon with a vertical
// gradient wide and plain at scale shifts 0 and 1, the native draw and
// the square model's: its main samples are the plain draw's, and a
// column of its plane holds more than the 32 levels a 5-bit channel
// can, since the 8-bit value steps across the lines unrounded.
func TestWideGouraudPolygon(t *testing.T) {
	for shift := uint32(0); shift <= 1; shift++ {
		n := 1 << shift
		wide := gouraudPolygon(shift, false)
		plain := wide
		plain.Pixel.Wide = 0
		bw, bp := wideBuffers(512, 256, shift, false), wideBuffers(512, 256, shift, false)
		Generate(bw, &wide, 0, 1)
		Generate(bp, &plain, 0, 1)
		if !bytes.Equal(bw.FB, bp.FB) {
			t.Fatalf("shift %d: main samples differ from the plain draw at byte %d", shift, firstDiffBytes(bw.FB, bp.FB))
		}
		width := 512 * n
		if levels := wideLevels(bw, &wide.Pixel, 200*n, func(k int) uint32 { return uint32((10*n+k)*width + 100*n) }); levels <= 32 {
			t.Fatalf("shift %d: %d levels down a column, want more than 32", shift, levels)
		}
	}
}

// TestWideGouraudSpriteAndLine draws a Gouraud sprite with a horizontal
// gradient through the walk's loop with the wide route, and a Gouraud
// line through generate: each has more than 32 levels along its
// gradient in the plane.
func TestWideGouraudSpriteAndLine(t *testing.T) {
	vram := new(compute.VDP1VRAM)
	const texel = 0x8000 | 16<<10 | 16<<5 | 16
	for i := range 128 * 64 {
		vram[i*2], vram[i*2+1] = texel>>8, texel&0xFF
	}
	sprite := DrawOp{Kind: OpNormalSprite, CharW: 128, CharH: 64, ColorMode: 5, Pixel: widePixel(4, 0, false)}
	sprite.X[0], sprite.Y[0] = 20, 20
	sprite.Gouraud = [4]uint32{0, 0x7FFF, 0x7FFF, 0}
	sprite.Pixel.Route = pixelRoute(&sprite.Pixel)
	b := wideBuffers(512, 256, 0, false)
	b.VRAM = vram
	b.Records = make(compute.LineRecords, 64)
	var st DrawState
	Draw(b, &sprite, &st)
	if n := wideLevels(b, &sprite.Pixel, 128, func(k int) uint32 { return uint32(40*512 + 20 + k) }); n <= 32 {
		t.Fatalf("sprite: %d levels along a row, want more than 32", n)
	}

	line := DrawOp{Kind: OpLine, Color: 0x8000 | 16<<10 | 16<<5 | 16, Pixel: widePixel(4, 0, false)}
	line.X[0], line.Y[0], line.X[1], line.Y[1] = 0, 240, 300, 240
	line.Gouraud[0], line.Gouraud[1] = 0, 0x7FFF
	b = wideBuffers(512, 256, 0, false)
	Generate(b, &line, 0, 1)
	if n := wideLevels(b, &line.Pixel, 301, func(k int) uint32 { return uint32(240*512 + k) }); n <= 32 {
		t.Fatalf("line: %d levels along it, want more than 32", n)
	}
}

// TestCombineWide holds each color calculation mode's 8-bit color to
// hand values: shadow halves the destination; the Gouraud correction
// adds g - 128 per channel, clamped; half luminance halves the source;
// half transparency averages it with the destination, keeping the low
// bit the 5-bit average drops, over an RGB destination, and keeps the
// source over a palette one.
func TestCombineWide(t *testing.T) {
	cases := []struct {
		name                            string
		cc, dst, dstColor, pixel, gWide uint32
		want                            uint32
	}{
		{"shadow", 1, 0x8000, 0x102030, 0x7FFF, 0, 0x081018},
		{"Gouraud", 4, 0, 0, 16, 0x0000A8, 0x0000AC},
		{"Gouraud clamps high", 4, 0, 0, 31, 0x0000FF, 0x0000FF},
		{"half luminance", 2, 0, 0, 31, 0, 0x00007F},
		{"half transparency over RGB", 3, 0x8000, 0x000002, 31, 0, 0x000080},
		{"half transparency keeps the low bit", 3, 0x8000, 0x000009, 2, 0, 0x00000C},
		{"half transparency over palette", 3, 0x0001, 0x0000FF, 2, 0, 0x000010},
		{"Gouraud half luminance", 6, 0, 0, 16, 0x0000A8, 0x000056},
		{"Gouraud half transparency", 7, 0x8000, 0x000004, 16, 0x0000A8, 0x000058},
	}
	for _, c := range cases {
		if got := CombineWide(c.cc, c.dst, c.dstColor, c.pixel, c.gWide); got != c.want {
			t.Errorf("%s: %#06x, want %#06x", c.name, got, c.want)
		}
	}
}

// putWide stores one dot of mode cc at (x, y) with the wide route.
func putWide(b *Buffers, cc, x, y, pixel, gWide uint32) PixelParams {
	p := widePixel(cc, 0, false)
	p.Route = pixelRoute(&p)
	PutDot(b, &p, int32(x), int32(y), pixel, 0, 0, &DotValues{GouraudWide: gWide})
	return p
}

// TestWideStoreRules holds the wide store to its rules: a half
// transparent RGB dot over an RGB pixel averages with the pixel's
// valid 8-bit color, or with the pixel expanded when its tag does not
// match; a store leaving the MSB clear writes no tag; and shadow over
// a palette pixel stores nothing.
func TestWideStoreRules(t *testing.T) {
	const x, y = 30, 40
	index := uint32(y*512 + x)
	for _, valid := range []bool{true, false} {
		b := wideBuffers(512, 256, 0, false)
		b.FB.PutU16BE(index*2, 0x8001)
		b.WideColors[index] = 0x00000F
		if valid {
			b.WideTags[index] = wideTag(0x8001, 0)
		} else {
			b.WideTags[index] = wideTag(0x8002, 0)
		}
		putWide(b, 3, x, y, 0x8002, 0)
		if px := b.FB.U16BE(index * 2); px != 0x8001 {
			t.Fatalf("valid %v: main sample %#04x, want 0x8001", valid, px)
		}
		want := uint32(0x00000C) // (16 + 8) / 2: the pixel expanded
		if valid {
			want = 0x00000F // (16 + 15) / 2
		}
		if b.WideColors[index] != want || b.WideTags[index] != wideTag(0x8001, 0) {
			t.Fatalf("valid %v: color %#06x tag %#08x, want %#06x and a matching tag", valid, b.WideColors[index], b.WideTags[index], want)
		}
	}

	b := wideBuffers(512, 256, 0, false)
	putWide(b, 2, x, y, 0x0010, 0)
	if b.FB.U16BE(index*2) != 0x0008 || b.WideTags[index] != 0 {
		t.Fatalf("MSB clear: pixel %#04x tag %#08x, want 0x0008 and no tag", b.FB.U16BE(index*2), b.WideTags[index])
	}

	b = wideBuffers(512, 256, 0, false)
	b.FB.PutU16BE(index*2, 0x0123)
	putWide(b, 1, x, y, 0x7FFF, 0)
	if b.FB.U16BE(index*2) != 0x0123 || b.WideTags[index] != 0 || b.WideColors[index] != 0 {
		t.Fatal("shadow over a palette pixel stored")
	}
}

// TestWideTagMatches holds the tag comparison to its rules: the pixel
// and the count must both match, the count in its low 16 bits, so a
// tag from 2^16 erases earlier matches, and a zero tag never matches a
// pixel with the MSB set.
func TestWideTagMatches(t *testing.T) {
	tag := wideTag(0x8123, 7)
	if !WideTagMatches(tag, 0x8123, 7) || WideTagMatches(tag, 0x8124, 7) || WideTagMatches(tag, 0x8123, 8) {
		t.Fatal("the pixel and the count must both match")
	}
	if !WideTagMatches(tag, 0x8123, 7+1<<16) {
		t.Fatal("the count does not wrap at 2^16")
	}
	if WideTagMatches(0, 0x8000, 0) {
		t.Fatal("a zero tag matches a pixel with the MSB set")
	}
}

// TestWideTagsLapse draws a wide Gouraud polygon at scale shifts 0 and
// 1, with and without side samples, then writes over it: a replace and
// a CPU write each leave tags that no longer match where they wrote,
// and a partial erase's count advance, with the pixels' values kept,
// lapses the colors of the groups it covers, to the pixel at its edges,
// and keeps the others. A shadow
// that leaves a pixel RGB black, then an erase to RGB black, reads
// black: the erase advanced the group's count.
func TestWideTagsLapse(t *testing.T) {
	for shift := uint32(0); shift <= 1; shift++ {
		for _, side := range []bool{false, true} {
			n := int32(1) << shift
			poly := gouraudPolygon(shift, side)
			b := wideBuffers(512, 256, shift, side)
			Generate(b, &poly, 0, 1)
			p := &poly.Pixel
			// The main sample of the pixel at physical index i.
			valid := func(i uint32) bool {
				px := uint32(b.FB.U16BE(i * 2))
				return px&0x8000 != 0 && WideTagMatches(b.WideTags[i], px, b.WideEraseCounts[wideGroup(p, i)])
			}
			at := func(x, y int32) uint32 { return uint32(y*p.FBWidth + x) }

			// A replace over the polygon's top rows.
			rep := DrawOp{Kind: OpPolygon, Color: 0x8000 | 0x7C00, Pixel: widePixel(0, shift, side)}
			rep.Pixel.Wide = 0
			rep.X = [4]int32{10 * n, 200 * n, 200 * n, 10 * n}
			rep.Y = [4]int32{10 * n, 10 * n, 20 * n, 20 * n}
			Generate(b, &rep, 0, 1)
			if valid(at(100*n, 15*n)) {
				t.Fatalf("shift %d side %v: a tag under the replace still matches", shift, side)
			}
			if !valid(at(100*n, 100*n)) {
				t.Fatalf("shift %d side %v: a tag outside the replace lapsed", shift, side)
			}
			// A CPU write of another value.
			b.FB.PutU16BE(at(100*n, 101*n)*2, 0x8000|0x03E0)
			if valid(at(100*n, 101*n)) {
				t.Fatalf("shift %d side %v: a tag under a CPU write still matches", shift, side)
			}
			// A partial erase, groups 4 through 7 of rows 50 to 60: native
			// columns 32 through 63. Its count advance alone, as an erase
			// that wrote each pixel's own value back would leave it: the
			// pixels keep their values, so a tag inside lapses only by its
			// group's count.
			cp := EraseCountParams{Group0: 4, Groups: 4, Row0: 50, RowGroups: 64}
			for i := range uint32(4 * 11) {
				AdvanceEraseCounts(b.WideEraseCounts, &cp, i)
			}
			for _, c := range []struct {
				x, y int32
				in   bool
			}{
				{32, 55, true}, {63, 55, true}, {31, 55, false}, {64, 55, false}, {40, 49, false}, {40, 61, false}, {40, 50, true}, {40, 60, true},
			} {
				i := at(c.x*n, c.y*n)
				if got := valid(i); got == c.in {
					t.Fatalf("shift %d side %v: native (%d, %d) valid %v after the partial erase, inside %v", shift, side, c.x, c.y, got, c.in)
				}
			}
		}
	}

	// Shadow to RGB black, then an erase to RGB black.
	b := wideBuffers(512, 256, 0, false)
	const x, y = 5, 6
	index := uint32(y*512 + x)
	b.FB.PutU16BE(index*2, 0x8001)
	b.WideColors[index], b.WideTags[index] = 0x00000F, wideTag(0x8001, 0)
	putWide(b, 1, x, y, 0, 0)
	if b.FB.U16BE(index*2) != 0x8000 || b.WideColors[index] != 0x000007 {
		t.Fatalf("shadow: pixel %#04x color %#06x, want 0x8000 and 0x000007", b.FB.U16BE(index*2), b.WideColors[index])
	}
	er := DrawOp{Kind: OpErase, Color: 0x8000, Pixel: widePixel(0, 0, false)}
	er.X[0], er.Y[0], er.X[2], er.Y[2] = 0, 0, 511, 255
	EraseRows(b.FB, &er, 0, OpLines(&er))
	cp := EraseCountParams{Groups: 64, RowGroups: 64}
	for i := range uint32(64 * 256) {
		AdvanceEraseCounts(b.WideEraseCounts, &cp, i)
	}
	p := widePixel(0, 0, false)
	if c := wideColorOf(b.WideColors, b.WideTags, index, 0x8000, b.WideEraseCounts[wideGroup(&p, index)]); c != 0 {
		t.Fatalf("RGB black after the erase reads %#06x, want black", c)
	}
}

// TestResolveSideWideSamples holds the side resolve of a wide round to
// each sample's own color: two samples starting at the same pixel over
// different 8-bit colors take a non-mesh fragment each through
// CombineWide from their own colors, though the one-walk shortcut
// would apply to their pixels.
func TestResolveSideWideSamples(t *testing.T) {
	const width = 8
	fb := make(compute.VDP1FB, 2*width*2)
	half := uint32(len(fb)) / 2
	colors := make(compute.VDP1WideColors, 2*width)
	tags := make(compute.VDP1WideTags, 2*width)
	counts := make(compute.VDP1WideEraseCounts, 1)
	frags := make(compute.VDP1WideFragments, 64)
	rs := &compute.RoundState{Stamps: make(compute.OrderStamps, 2*width), Heads: make(compute.FragmentHeads, width), Pool: make(compute.FragmentPool, 256)}
	meshOps := new(compute.MeshOps)
	const v = 0x8000 | 0x0421
	fb.PutU16BE(0, v)
	fb.PutU16BE(half, v)
	colors[0], tags[0] = 0x000010, wideTag(v, 0)
	colors[half/2], tags[half/2] = 0x000020, wideTag(v, 0)
	p := PixelParams{CC: 3, Wide: 1, Side: 1, Pass: PassTag}
	b := &Buffers{FB: fb, Round: rs, WideFragments: frags}
	appendFragment(b, &p, 0, LineKey(0, 0), 0x8000|0x0003, 0, &DotValues{})
	ResolveSide(fb, colors, tags, counts, rs, frags, meshOps, &SideResolveParams{FBWidth: width, Wide: 1}, 0)
	if fb.U16BE(0) != fb.U16BE(half) {
		t.Fatalf("samples %#04x and %#04x, want equal", fb.U16BE(0), fb.U16BE(half))
	}
	if want := CombineWide(3, v, 0x000010, 0x8003, 0); colors[0] != want {
		t.Fatalf("mesh sample color %#06x, want %#06x", colors[0], want)
	}
	if want := CombineWide(3, v, 0x000020, 0x8003, 0); colors[half/2] != want {
		t.Fatalf("plain sample color %#06x, want %#06x", colors[half/2], want)
	}
}

// firstDiffBytes is the first index where a and b differ.
func firstDiffBytes(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}
