// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import (
	"slices"
	"testing"

	"github.com/user-none/erings/core/compute"
)

// builderRow is one hand-made native layer row for the builder: per
// native dot the layer word and the checker flag.
type builderRow struct {
	words []uint32
	flags []byte
}

// buildRow runs the builder over the row at the scale shift, each
// native dot N sub-dots, in one call or split at the given dots, and
// returns the layer row at the scale.
func buildRow(r builderRow, shift uint32, rowFlag uint32, checked bool, splits []int32) []uint32 {
	n := int32(1) << shift
	width := int32(len(r.words)) << shift
	var in SideBuildInputs
	in.Layers[2] = make(compute.Layer, 64<<shift)
	for x := range width {
		in.Layers[2][x] = r.words[x>>shift]
	}
	in.Flags[2] = make(compute.LayerFlags, 16)
	copy(in.Flags[2], r.flags)
	in.RowFlags = compute.RowFlags{rowFlag}
	p := SideBuildParams{Width: width, FlagWidth: int32(len(r.flags)), Shift: shift}
	if checked {
		p.Checked[2] = 1
	}
	var st SideBuildState
	x0 := int32(0)
	for _, s := range append(splits, width) {
		BuildSideSpan(&in, &p, &st, x0, min(s*n, width))
		x0 = min(s*n, width)
	}
	return in.Layers[2][:width]
}

// TestBuildSideSpan holds the builder to its rules over a checker row
// at scale shifts 0 to 2: pattern dots transparent, a hole with two
// pattern neighbors the mean of their colors with the left one's
// priority and color calculation, a hole with one pattern neighbor that
// neighbor's word, unflagged dots unchanged, and the same row when the
// software schedule splits the row across calls. A row flag other than
// 2 and an unchecked layer leave the row unchanged.
func TestBuildSideSpan(t *testing.T) {
	const (
		a = 0x05102030 // priority 5, color 30 20 10
		b = 0x8670A0E0 // color calculation, priority 6, color E0 A0 70
		s = 0x03445566 // an unflagged opaque dot
	)
	r := builderRow{
		words: []uint32{s, a, 0, b, 0, a, 0, s, 0, 0},
		flags: []byte{0, 1, 2, 1, 2, 1, 2, 0, 2, 0},
	}
	mean := func(l, rt uint32, keep uint32) uint32 {
		return keep&^ColorMask | PackColor((ColorR(l)+ColorR(rt))/2, (ColorG(l)+ColorG(rt))/2, (ColorB(l)+ColorB(rt))/2)
	}
	want := []uint32{
		s,             // unflagged
		0,             // pattern
		mean(a, b, a), // hole between a and b: left's priority and calculation
		0,             // pattern
		mean(b, a, b), // hole between b and a
		0,             // pattern
		a,             // hole with only the left a: the right neighbor is not flagged
		s,             // unflagged
		0,             // flagged hole with no pattern neighbor: left unflagged, right transparent
		0,             // unflagged transparent
	}
	for shift := uint32(0); shift <= 2; shift++ {
		for _, splits := range [][]int32{nil, {1}, {3, 4}, {2, 5, 8}} {
			got := buildRow(r, shift, 2, true, splits)
			for x, w := range got {
				if w != want[x>>shift] {
					t.Fatalf("shift %d splits %v sub-dot %d (native %d): %#08x, want %#08x", shift, splits, x, x>>shift, w, want[x>>shift])
				}
			}
		}
		orig := make([]uint32, len(r.words)<<shift)
		for x := range orig {
			orig[x] = r.words[x>>shift]
		}
		if got := buildRow(r, shift, 1, true, nil); !slices.Equal(got, orig) {
			t.Fatalf("shift %d: a row flagged 1 was changed", shift)
		}
		if got := buildRow(r, shift, 2, false, nil); !slices.Equal(got, orig) {
			t.Fatalf("shift %d: an unchecked layer was changed", shift)
		}
	}
}

// TestRowFlagsPerRecord holds the row flags to one word per record, at
// the row slot shifted right by the scale shift: the builder and the
// second composite of slot 3 at scale shift 1 read record 1's word, not
// slot 3's, and a checker run on record 1 marks record 1's word alone.
func TestRowFlagsPerRecord(t *testing.T) {
	const shift, slot = 1, 3
	const word = 0x05102030

	var in SideBuildInputs
	in.Layers[0] = make(compute.Layer, 8)
	for x := range in.Layers[0] {
		in.Layers[0][x] = word
	}
	in.Flags[0] = compute.LayerFlags{CheckerNone, CheckerPattern, CheckerNone, CheckerNone}
	p := SideBuildParams{Width: 2, Slot: slot, FlagRow: slot >> shift, FlagWidth: 1, Shift: shift}
	p.Checked[0] = 1
	in.RowFlags = compute.RowFlags{0, 0, 0, 2}
	var st SideBuildState
	BuildSideSpan(&in, &p, &st, 0, 2)
	if in.Layers[0][6] != word || in.Layers[0][7] != word {
		t.Fatal("the builder read the slot's row flag, not the record's")
	}
	in.RowFlags = compute.RowFlags{0, 2, 0, 0}
	BuildSideSpan(&in, &p, &st, 0, 2)
	if in.Layers[0][6] != 0 || in.Layers[0][7] != 0 {
		t.Fatal("the builder did not take the record's row flag of 2")
	}

	const width = 16
	const first = 0xFF000000
	cp := CompositeParams{Y: slot, Width: width, ScaleShift: shift, BackRGB: 0xFFFFFF}
	cp.Runs.N, cp.Runs.Runs[0] = 1, WindowRun{X0: 0, X1: width}
	cells := compute.SideCells{1, 1, 1, 1}
	out := make(compute.Framebuffer, width)
	for _, flags := range []compute.RowFlags{{0, 0, 0, 1}, {0, 1, 0, 0}} {
		for x := range out {
			out[x] = first
		}
		CompositeSideSpan(&CompositeInputs{}, out, flags, cells, &cp, 0, width)
		if changed := out[0] != first; changed != (flags[1] != 0) {
			t.Fatalf("row flags %v: second composite ran %v, want it by the record's word", flags, changed)
		}
	}

	var w checkerWord
	w.Cols = 8 + 2*checkerMargin
	w.Op[checkerMid] = checkerLow(w.Cols)
	rowFlags := make(compute.RowFlags, 4)
	flags := make(compute.LayerFlags, 16)
	marked := make(compute.SideCells, 2)
	checkerMarkRun(flags, rowFlags, marked, &w, checkerLow(w.Cols), 2, 8<<shift, 0, shift, 8)
	if !slices.Equal(rowFlags, compute.RowFlags{0, 2, 0, 0}) {
		t.Fatalf("a checker run on record 1 marked row flags %v, want record 1's word alone", rowFlags)
	}
}

// TestCheckerCellRun holds the checker's run read of a cell row to the
// per-dot read (cellDotOpaque) over random VRAM: every color mode, 1x1
// and 2x2 characters, the transparent code on and off, each flip, each
// dot row, and each run inside a cell, the opacity read alone (the
// masks of the 16- and 256-color modes) and the colors read alone of
// every dot.
func TestCheckerCellRun(t *testing.T) {
	var vram compute.VDP2VRAM
	seed := uint32(12345)
	for i := range vram {
		seed = seed*1103515245 + 12345
		b := byte(seed >> 16)
		if b&3 == 0 {
			b = 0
		}
		vram[i] = b
	}
	for mode := uint32(0); mode <= 4; mode++ {
		for _, big := range []bool{false, true} {
			for _, transpOff := range []bool{false, true} {
				s := ScreenParams{ColorMode: mode, Char2x2: big, TranspOff: transpOff}
				prepareScreenRow(&s)
				for flips := range 4 {
					cell := checkerCell{Char: 0x123, Pal: 0x15, HFlip: flips&1 != 0, VFlip: flips&2 != 0}
					for dotY := int32(0); dotY < s.CharPx; dotY++ {
						for dotX := int32(0); dotX < s.CharPx; dotX++ {
							n := CellDots - dotX&(CellDots-1)
							var op, col checkerWord
							op.Cols, col.Cols = uint32(n)+3, uint32(n)+3
							checkerCellRun(&vram, &s, &cell, &op, checkerMid, 3, dotX, dotY, n, false)
							checkerCellRun(&vram, &s, &cell, &col, checkerMid, 3, dotX, dotY, n, true)
							runCols := (uint64(1)<<uint32(n) - 1) << 3
							if op.Op[checkerMid]&^runCols != 0 || col.Op != [checkerRows]uint64{} {
								t.Fatalf("mode %d 2x2 %v flips %d dot (%d, %d): opacity outside the run's columns, or opacity from the color read", mode, big, flips, dotX, dotY)
							}
							for k := int32(0); k < n; k++ {
								opaque, color := cellDotOpaque(&vram, &s, cell.Char, cell.Pal, cell.HFlip, cell.VFlip, dotX+k, dotY)
								gotOp := op.Op[checkerMid]>>uint32(3+k)&1 != 0
								gotCol := col.Col[checkerWordCols+uint32(3+k)]
								if gotOp != opaque || gotCol != color {
									t.Fatalf("mode %d 2x2 %v transparent code off %v flips %d dot (%d, %d): run read %v %#x, per-dot %v %#x", mode, big, transpOff, flips, dotX+k, dotY, gotOp, gotCol, opaque, color)
								}
							}
						}
					}
				}
			}
		}
	}
}

// TestCheckerStripsNeeded holds the opacity-only test for reading the
// strip's colors to the strip it stands for, over random word runs of
// every length whose rows are 50% checkers broken by random dots and
// whose colors are mostly one: where it reports no need, the strip
// covers no dot the blocks leave, whatever the colors. It also holds
// some runs to need the colors and to gain dots from them.
func TestCheckerStripsNeeded(t *testing.T) {
	seed := uint32(99)
	rnd := func(n uint32) uint32 {
		seed = seed*1103515245 + 12345
		return seed >> 8 % n
	}
	gained := 0
	for i := range 200000 {
		var w checkerWord
		cnt := 1 + rnd(CheckerWordDots)
		w.Cols, w.Par = cnt+2*checkerMargin, rnd(2)
		for r := uint32(0); r < checkerRows; r++ {
			alt := uint64(0xAAAAAAAAAAAAAAAA)
			if (w.Par+r)&1 != 0 {
				alt = 0x5555555555555555
			}
			if rnd(2) == 0 {
				alt = ^alt
			}
			w.Op[r] = alt
			for range rnd(6) {
				w.Op[r] ^= uint64(1) << rnd(w.Cols)
			}
			w.Op[r] &= checkerLow(w.Cols)
		}
		for j := range w.Col {
			w.Col[j] = rnd(16) / 15
		}
		cover := checkerBlocks(&w)
		dots := checkerLow(w.Cols-checkerMargin) &^ checkerLow(checkerMargin)
		strips := checkerStrips(&w) & dots &^ cover
		need := checkerStripsNeeded(&w, cover)
		if !need && strips != 0 {
			t.Fatalf("run %d: no need reported, but the strip covers %#x", i, strips)
		}
		if strips != 0 {
			gained++
		}
	}
	if gained == 0 {
		t.Fatal("no run gained dots from the strip: the test does not reach it")
	}
}

// TestNBGCheckerRun holds the run of a normal scroll screen's checker
// word to the dot-by-dot walk it replaces over random rows: scroll
// fractions, line increments near one source dot per native dot, scale
// shifts 0 to 2, vertical cell scroll on and off with random table
// offsets, and runs from every native dot to a limit.
func TestNBGCheckerRun(t *testing.T) {
	var vram compute.VDP2VRAM
	seed := uint32(7)
	rnd := func(n uint32) uint32 {
		seed = seed*1103515245 + 12345
		return seed >> 8 % n
	}
	for i := range vram {
		vram[i] = byte(rnd(256))
	}
	for i := range 20000 {
		shift := rnd(3)
		n := int32(1) << shift
		p := NBGParams{
			LineScrollXFP: int32(rnd(1 << 20)),
			LineIncXFP:    []int32{0x100, 0x100, 0x100, 0xFF, 0x101, 0x180, 0x80}[rnd(7)],
			BaseSyFP:      int32(rnd(1 << 18)),
			VCSCEnabled:   rnd(2) == 0,
			VCSCTableAddr: rnd(0x1000) * 4,
			VCSCStride:    4,
		}
		p.Screen.ScaleShift = shift
		if rnd(4) == 0 {
			// Every cell column's offset the same, so runs cross cells.
			for c := uint32(0); c < 64; c++ {
				copy(vram[p.VCSCTableAddr+c*4:], vram[p.VCSCTableAddr:p.VCSCTableAddr+4])
			}
		}
		fracBits := nbgFracBits(&p)
		x := int32(rnd(320)) << shift
		x1 := x + int32(1+rnd(40))<<shift
		sx0, sy := nbgSourceX(&p, x, fracBits), NBGCellSourceY(&vram, &p, x)
		want := int32(1)
		for want < CheckerWordDots && x+want*n < x1 {
			if nbgSourceX(&p, x+want*n, fracBits) != sx0+want || p.VCSCEnabled && NBGCellSourceY(&vram, &p, x+want*n) != sy {
				break
			}
			want++
		}
		if got := nbgCheckerRun(&vram, &p, x, x1, sx0, sy, fracBits, p.VCSCEnabled); got != want {
			t.Fatalf("case %d (%+v, x %d, x1 %d): run %d, want %d", i, p, x, x1, got, want)
		}
	}
}

// TestRBGPatternAddr holds the checker detection's rotation pattern name
// address to the map's layout: 4 by 4 planes left to right then top to
// bottom, each from the parameter set's own map register, pages in a
// plane by the page count of the set that gives it, cells in a page. It
// covers 1x1 and 2x2 characters, one- and two-word pattern names, one
// and two pages each way in each set, both sets, and the page count
// from either set, over every cell of the map.
func TestRBGPatternAddr(t *testing.T) {
	for _, big := range []bool{false, true} {
		for _, word1 := range []bool{false, true} {
			var p RBGParams
			p.Screen.Char2x2, p.Screen.PNWord1 = big, word1
			PrepareRBGRow(&p)
			s := &p.Screen
			for set := range p.Param {
				q := &p.Param[set]
				q.PlanePagesH = int32(1 + set)
				q.PlaneCellsH, q.PlaneCellsV = s.MapDim*int32(1+set), s.MapDim*int32(2-set)
				q.MapOffset = uint32(1 + set)
				for i := range q.MapRegs {
					q.MapRegs[i] = uint32(3*i + 7*set + 1)
				}
			}
			var g rbgMapGeom
			rbgCheckerGeom(&g, &p)
			for rp := range int32(2) {
				for pages := range int32(2) {
					q := &p.Param[rp]
					for cy := range 4 * q.PlaneCellsV {
						for cx := range 4 * q.PlaneCellsH {
							plane := (cy/q.PlaneCellsV)*4 + cx/q.PlaneCellsH
							inX, inY := cx%q.PlaneCellsH, cy%q.PlaneCellsV
							page := (inY/s.MapDim)*p.Param[pages].PlanePagesH + inX/s.MapDim
							cell := (inY%s.MapDim)*s.MapDim + inX%s.MapDim
							want := (q.MapRegs[plane]&0x3F|q.MapOffset<<6)*s.PageBoundary + uint32(page)*s.PageBoundary + uint32(cell)*s.EntrySize
							if got := rbgPatternAddr(&p, &g, rp, pages, cx, cy); got != want {
								t.Fatalf("2x2 %v one word %v set %d pages from %d cell (%d, %d): %#x, want %#x", big, word1, rp, pages, cx, cy, got, want)
							}
						}
					}
				}
			}
		}
	}
}

// TestRBGSpanAgreesWithDetection holds the checker detection's reads of
// a rotation scroll screen's dots (rbgCellOpaque, rbgBitmapOpaque) to
// the rotation spans, which keep their own copy of the addressing and
// the screen-over handling in their per-dot loop: over random VRAM and
// random rows of either parameter set, every color mode, cell and
// bitmap screens, the four screen-over modes, the transparent code on
// and off, scale shifts 0 and 1, and map positions inside and past the
// map, each dot the span writes is transparent exactly when detection
// reads its map position (rbgDot) as transparent. A dot the span writes
// is 0 exactly when transparent, the screen's priority not 0.
func TestRBGSpanAgreesWithDetection(t *testing.T) {
	// An xorshift generator: the VRAM must not repeat at a power-of-two
	// stride, or a read moved by a wrong wrap reads the same bytes.
	var vram compute.VDP2VRAM
	seed := uint32(31)
	rnd := func(n uint32) uint32 {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return seed % n
	}
	for i := range vram {
		if b := byte(rnd(256)); b&3 != 0 {
			vram[i] = b
		}
	}
	cram := new(compute.CRAM)
	pal := new(compute.Palette)
	lcb := make(compute.LineColor, 1024)
	const width = 256
	var opaque, transparent, outside int
	for i := range 3000 {
		var p RBGParams
		shift := rnd(2)
		p.Width, p.DispY = width, int32(rnd(224))
		p.Screen.ScaleShift = shift
		p.Screen.Priority = 7
		p.Screen.ColorMode = rnd(5)
		p.Screen.TranspOff = rnd(4) == 0
		p.Screen.Bitmap = rnd(2) == 0
		p.Screen.Char2x2, p.Screen.PNWord1 = rnd(2) == 0, rnd(2) == 0
		p.Screen.BmpWidth, p.Screen.BmpHeight = int32(512<<rnd(2)), int32(256<<rnd(2))
		p.Screen.BmpPalette = rnd(8) << 8
		PrepareRBGRow(&p)
		p.RPMode = rnd(2)
		for set := range p.Param {
			q := &p.Param[set]
			q.Kx, q.Ky = 1<<16, 1<<16
			q.PlanePagesH = int32(1 + rnd(2))
			q.PlaneCellsH, q.PlaneCellsV = p.Screen.MapDim*q.PlanePagesH, p.Screen.MapDim*int32(1+rnd(2))
			q.TotalPixH, q.TotalPixV = 4*q.PlaneCellsH*p.Screen.CharPx, 4*q.PlaneCellsV*p.Screen.CharPx
			if p.Screen.Bitmap {
				q.TotalPixH, q.TotalPixV = p.Screen.BmpWidth, p.Screen.BmpHeight
			}
			q.MapOffset = rnd(8)
			for j := range q.MapRegs {
				q.MapRegs[j] = rnd(64)
			}
			q.BitmapBase = rnd(4) * 0x20000
			q.ScreenOver, q.OVPNR = rnd(4), rnd(0x10000)
			q.Xsp = (int64(rnd(uint32(q.TotalPixH)+1200)) - 600) << (10 + shift)
			q.Ysp = (int64(rnd(uint32(q.TotalPixV)+1200)) - 600) << (10 + shift)
			q.DX = int64([]int32{1, -1, 3, -5, 17}[rnd(5)]) << 10
			q.DY = int64([]int32{0, 1, -2, 7}[rnd(4)]) << 10
		}
		var g rbgMapGeom
		rbgCheckerGeom(&g, &p)
		var cell checkerCell
		out := make(compute.Layer, width)
		if p.Screen.Bitmap {
			RBGBitmapSpan(&vram, cram, pal, out, lcb, &p, 0, width)
		} else {
			RBGCellSpan(&vram, cram, pal, out, lcb, &p, 0, width)
		}
		for x := int32(0); x < width; x++ {
			sel, pages, mapX, mapY, _ := rbgDot(&vram, cram, lcb, &p, uint32(x), x, int64(x))
			var op bool
			if p.Screen.Bitmap {
				op, _ = rbgBitmapOpaque(&vram, &p, sel&1, mapX, mapY)
			} else {
				op, _ = rbgCellOpaque(&vram, &p, &g, &cell, sel&1, pages, mapX, mapY, x>>shift, p.DispY)
			}
			if got := out[x] != 0; got != op {
				t.Fatalf("case %d dot %d (map %d, %d, set %d, screen-over %d, bitmap %v, mode %d): span opaque %v, detection %v", i, x, mapX, mapY, sel, p.Param[sel&1].ScreenOver, p.Screen.Bitmap, p.Screen.ColorMode, got, op)
			}
			if op {
				opaque++
			} else {
				transparent++
			}
			q := &p.Param[sel&1]
			if mapX < 0 || mapX >= q.TotalPixH || mapY < 0 || mapY >= q.TotalPixV {
				outside++
			}
		}
	}
	if opaque == 0 || transparent == 0 || outside == 0 {
		t.Fatalf("dots opaque %d, transparent %d, past the map %d: the cases do not reach every kind", opaque, transparent, outside)
	}
}
