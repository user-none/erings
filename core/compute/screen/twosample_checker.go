// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import "github.com/user-none/erings/core/compute"

// The VDP2 50% checker detection of mesh transparency: the checker
// entries, which mark each native dot's checker flag (compute.LayerFlags)
// and the row flags and side cells the builder and the second composite
// read (twosample.go), the rule they apply, their reads of the screens'
// dot data, and the dot and source position helpers the spans share.

// rbgMapGeom is a cell-mode rotation scroll screen row's map geometry
// as shifts and masks, which checker detection addresses the map by
// (rbgPatternAddr; a normal scroll screen's are in its row's params,
// nbgPatternAddr): the character, page, and plane sizes are powers of
// two, so detection's lookups divide by none of them. The plane sizes
// are per rotation parameter set.
type rbgMapGeom struct {
	CharShift   uint32    // log2 of the character's dots across
	MapShift    uint32    // log2 of a page's cells across
	MapMask     int32     // a page's cells across, less 1
	CellsHShift [2]uint32 // log2 of a plane's cells across, by parameter set
	CellsVShift [2]uint32
	CellsHMask  [2]int32 // a plane's cells across, less 1, by parameter set
	CellsVMask  [2]int32
}

// rbgCheckerGeom fills g for rotation scroll screen row p, the plane
// sizes of both parameter sets.
func rbgCheckerGeom(g *rbgMapGeom, p *RBGParams) {
	g.CharShift, g.MapShift = sizeLog2(p.Screen.CharPx), sizeLog2(p.Screen.MapDim)
	g.MapMask = p.Screen.MapDim - 1
	g.CellsHShift[0], g.CellsVShift[0] = sizeLog2(p.Param[0].PlaneCellsH), sizeLog2(p.Param[0].PlaneCellsV)
	g.CellsHMask[0], g.CellsVMask[0] = p.Param[0].PlaneCellsH-1, p.Param[0].PlaneCellsV-1
	g.CellsHShift[1], g.CellsVShift[1] = sizeLog2(p.Param[1].PlaneCellsH), sizeLog2(p.Param[1].PlaneCellsV)
	g.CellsHMask[1], g.CellsVMask[1] = p.Param[1].PlaneCellsH-1, p.Param[1].PlaneCellsV-1
}

// checkerCell is the last cell a detection lookup decoded: its cell
// position, for a rotation screen its parameter sets (bit 0 the set,
// bit 1 the set giving the page count), and its pattern name's
// character, palette, and flips. Most of a dot's probes fall in its own
// cell or the one beside it, so a lookup in the same cell reads only
// the dot.
type checkerCell struct {
	Valid     bool
	CX, CY    int32
	Sets      int32
	Char, Pal uint32
	HFlip     bool
	VFlip     bool
}

// rbgPatternAddr is the byte address of the pattern name of cell
// (cx, cy) of a cell-mode rotation scroll screen's map, inside it,
// under parameter set rp, whose page count is parameter set pages's:
// the map's plane of 4 by 4, the plane's page, and the page's cell.
func rbgPatternAddr(p *RBGParams, g *rbgMapGeom, rp, pages, cx, cy int32) uint32 {
	planeX := (cx >> g.CellsHShift[rp&1]) & 3
	planeY := (cy >> g.CellsVShift[rp&1]) & 3
	planeIdx := planeY*4 + planeX
	localCellX := cx & g.CellsHMask[rp&1]
	localCellY := cy & g.CellsVMask[rp&1]
	pageX := localCellX >> g.MapShift
	pageY := localCellY >> g.MapShift
	pageCellX := localCellX & g.MapMask
	pageCellY := localCellY & g.MapMask
	combined := p.Param[rp&1].MapRegs[planeIdx&15]&0x3F | p.Param[rp&1].MapOffset<<6
	pagesH := p.Param[pages&1].PlanePagesH
	return combined*p.Screen.PageBoundary + uint32(pageY*pagesH+pageX)*p.Screen.PageBoundary + uint32(pageCellY*p.Screen.MapDim+pageCellX)*p.Screen.EntrySize
}

// paletteDotTransparent reports whether a palette-format dot is
// transparent: dot color 0 with the transparent code enabled.
func paletteDotTransparent(dot uint32, transpOff bool) bool {
	return dot == 0 && !transpOff
}

// rgb15Transparent reports whether a 32K-color dot is transparent: its
// MSB clear with the transparent code enabled.
func rgb15Transparent(raw uint32, transpOff bool) bool {
	return raw&0x8000 == 0 && !transpOff
}

// rgb24Transparent reports whether a 16M-color dot is transparent: not
// opaque with the transparent code enabled.
func rgb24Transparent(opaque, transpOff bool) bool {
	return !opaque && !transpOff
}

// The 50% checker rule. A dot is a checker dot when some checkerBlock
// by checkerBlock block of dots containing it, at any of its positions
// in the block, is a 50% checker, or, failing that, when some strip
// block, two rows by checkerStripCols columns containing it, is a 50%
// checker whose opaque dots all have one color (a palette dot's palette
// and dot color, or an RGB dot's color). Every dot of a checker region
// checkerBlock or more dots each way passes, its middle rows and
// columns included; the strip catches meter strips two or three rows
// tall between solid rows. Art whose dots alternate only along lines,
// such as crossing lines of 1-dot holes, fails both: the whole block
// rejects it, and it does not alternate checkerStripCols dots along a
// row; the one color rejects short runs of busy art.
//
// In a 50% checker each dot's opacity XOR the parity of its column plus
// row is the same, so a block is a checker exactly when that value, P,
// is equal over the block. The rule runs on a word of up to
// CheckerWordDots native dots at once with bit masks: per source row
// the opacity of the word's columns and checkerMargin more each side,
// so equal runs along a row and across rows are shifts and ANDs, and
// the dots a passing block covers are the block's positions ORed back.

// checkerBlock is the checker block's size on each axis.
const checkerBlock = 4

// checkerStripCols is the strip block's width, a cell's; it is two
// rows tall.
const checkerStripCols = 8

// CheckerWordDots is the native dots of a checker word, the unit the
// GPU dispatches the checker entries per, and
// checkerMargin the columns read each side of them: a strip block
// reaches checkerStripCols-1 dots from the dot it covers.
// checkerWordCols is the columns a word reads, at most, rounded up.
const (
	CheckerWordDots = 32
	checkerMargin   = checkerStripCols - 1
	checkerWordCols = 48
)

// checkerRows is the source rows a word reads: the dots' own and
// checkerBlock-1 above and below. Row index r is distance down plus
// checkerBlock-1. The strip reads rows checkerMid-1 to checkerMid+1,
// the colors of which checkerWord keeps.
const (
	checkerRows = 2*(checkerBlock-1) + 1
	checkerMid  = checkerBlock - 1
)

// checkerWord is the masks of one run of a word's dots whose source
// dots are adjacent in one source row: the run's columns and
// checkerMargin more each side, Cols in all, bit j for column j of
// them. Par is the parity of the first column's source column plus the
// dots' source row. Op holds per row the opacity, Col the colors of
// the strip's three rows, row checkerMid-1 first, which are read only
// when a strip block can cover a dot the blocks leave
// (checkerStripsNeeded).
type checkerWord struct {
	Cols uint32
	Par  uint32
	Op   [checkerRows]uint64
	Col  [3 * checkerWordCols]uint32
}

// checkerLow is the mask of a word run's Cols columns.
func checkerLow(cols uint32) uint64 {
	return uint64(1)<<cols - 1
}

// checkerP is row r's P mask of word run w: the opacity XOR the parity
// of column plus source row, over the run's columns, row r's source row
// being the dots' plus checkerRowDy(r).
func checkerP(w *checkerWord, r uint32) uint64 {
	alt := uint64(0xAAAAAAAAAAAAAAAA)
	if (w.Par+r-checkerMid)&1 != 0 {
		alt = 0x5555555555555555
	}
	return (w.Op[r] ^ alt) & checkerLow(w.Cols)
}

// checkerRun is the mask of the columns j of a run's columns where the
// n columns from j are equal in P mask p, j at most cols-n.
func checkerRun(p uint64, n, cols uint32) uint64 {
	eq := ^(p ^ p>>1)
	run := checkerLow(cols - n + 1)
	for k := uint32(0); k+1 < n; k++ {
		run &= eq >> k
	}
	return run
}

// checkerSpread is the columns of mask m's set columns and the n-1
// after each: the columns the blocks starting at m's columns cover.
func checkerSpread(m uint64, n uint32) uint64 {
	out := m
	for k := uint32(1); k < n; k++ {
		out |= m << k
	}
	return out
}

// checkerMayPass reports whether any dot of word run w can be a checker
// dot from its own row alone: a block needs checkerBlock equal P
// columns there, and a strip block checkerStripCols, which hold those.
func checkerMayPass(w *checkerWord) bool {
	return checkerRun(checkerP(w, checkerMid), checkerBlock, w.Cols) != 0
}

// checkerReach reports whether word run w, its rows read to d from the
// dots' row each way, has columns from which checkerBlock columns are
// equal in P, and equal across the rows, from the dots' row through d
// rows up or through d rows down. Every block and strip block holds the
// dots' row and the row one up or one down, so at d of 1 none passes
// without it; a block reaching three rows from the dots' row holds the
// two rows between, so at d of 2 none reaches the third without it. A
// row not read is 0 in Op, its P alternating, so it holds no run.
func checkerReach(w *checkerWord, d uint32) bool {
	p0 := checkerP(w, checkerMid)
	up := checkerRun(p0, checkerBlock, w.Cols)
	down, pu, pd := up, p0, p0
	for k := uint32(1); k <= d; k++ {
		a, b := checkerP(w, checkerMid-k), checkerP(w, checkerMid+k)
		up &= checkerRun(a, checkerBlock, w.Cols) & ^(a ^ pu)
		down &= checkerRun(b, checkerBlock, w.Cols) & ^(b ^ pd)
		pu, pd = a, b
	}
	return up|down != 0
}

// checkerBlocks is the columns of word run w a passing block covers:
// for each block of checkerBlock rows containing the dots' row, the
// columns from which checkerBlock columns are equal in P in each row
// and equal across the rows, spread over the block's columns.
func checkerBlocks(w *checkerWord) uint64 {
	var p, h [checkerRows]uint64
	for r := uint32(0); r < checkerRows; r++ {
		p[r] = checkerP(w, r)
		h[r] = checkerRun(p[r], checkerBlock, w.Cols)
	}
	var cover uint64
	for t := uint32(0); t+checkerBlock <= checkerRows; t++ {
		b := h[t]
		for r := t + 1; r < t+checkerBlock; r++ {
			b &= h[r] & ^(p[r-1] ^ p[r])
		}
		cover |= checkerSpread(b, checkerBlock)
	}
	return cover
}

// checkerSameColor is the mask of the columns j of word run w's strip
// row s (0 for row checkerMid-1) where the dots at j and j+gap of row s
// and row s+down have one color.
func checkerSameColor(w *checkerWord, s, down, gap uint32) uint64 {
	var m uint64
	for j := uint32(0); j+gap < w.Cols; j++ {
		if w.Col[s*checkerWordCols+j] == w.Col[(s+down)*checkerWordCols+j+gap] {
			m |= uint64(1) << j
		}
	}
	return m
}

// checkerStrips is the columns of word run w a passing strip block
// covers: for each pair of rows of the strip's three, the columns from
// which checkerStripCols columns are equal in P in both rows and equal
// across them, with every opaque dot's color equal to the opaque dot's
// two columns on in its row (pairs from the block's first column to
// its checkerStripCols-3rd) and one opaque dot's color equal to the
// diagonal opaque dot's in the other row, spread over the block's
// columns. The opaque dots of a checker strip are the dots of alternate
// columns in each row, so those pairs and the one diagonal chain them
// all.
func checkerStrips(w *checkerWord) uint64 {
	var p, h, row [3]uint64
	for s := uint32(0); s < 3; s++ {
		r := checkerMid - 1 + s
		p[s] = checkerP(w, r)
		h[s] = checkerRun(p[s], checkerStripCols, w.Cols)
		pairs := ^w.Op[r] | checkerSameColor(w, s, 0, 2)
		row[s] = checkerLow(w.Cols)
		for k := uint32(0); k+2 < checkerStripCols; k++ {
			row[s] &= pairs >> k
		}
	}
	var cover uint64
	for s := uint32(0); s < 2; s++ {
		a, b := w.Op[checkerMid-1+s], checkerSameColor(w, s, 1, 1)
		c := checkerSameColorBack(w, s)
		link := (a & b) | ((a >> 1) & c)
		m := h[s] & h[s+1] & ^(p[s] ^ p[s+1]) & row[s] & row[s+1] & link
		cover |= checkerSpread(m, checkerStripCols)
	}
	return cover
}

// checkerSameColorBack is the mask of the columns j of word run w's
// strip row s where the dot at j+1 of row s and the dot at j of row s+1
// have one color.
func checkerSameColorBack(w *checkerWord, s uint32) uint64 {
	var m uint64
	for j := uint32(0); j+1 < w.Cols; j++ {
		if w.Col[s*checkerWordCols+j+1] == w.Col[(s+1)*checkerWordCols+j] {
			m |= uint64(1) << j
		}
	}
	return m
}

// checkerStripsNeeded reports whether a strip block can cover a dot of
// word run w that the blocks' cover leaves, from the opacity alone: some
// pair of the strip's rows has checkerStripCols columns equal in P in
// both rows and equal across them (checkerStrips) whose block holds
// such a dot. Only then does the strip need the rows' colors. The
// checker dots are the dots a passing block covers and, of the rest,
// those a passing strip block covers.
func checkerStripsNeeded(w *checkerWord, cover uint64) bool {
	dots := checkerLow(w.Cols-checkerMargin) &^ checkerLow(checkerMargin)
	if cover&dots == dots {
		return false
	}
	var p, h [3]uint64
	for s := uint32(0); s < 3; s++ {
		p[s] = checkerP(w, checkerMid-1+s)
		h[s] = checkerRun(p[s], checkerStripCols, w.Cols)
	}
	m := h[0]&h[1]&^(p[0]^p[1]) | h[1]&h[2]&^(p[1]^p[2])
	return checkerSpread(m, checkerStripCols)&dots&^cover != 0
}

// checkerRead is the progress of a word run's row reads
// (checkerNextRow): Next is the reads made so far, Row and Colors the
// read to make, a row's colors with Colors set and its opacity
// otherwise, and Cover the columns a passing block or strip block
// covers, complete once no read is left.
type checkerRead struct {
	Next   uint32
	Row    uint32
	Colors bool
	Cover  uint64
}

// checkerNextRow gives the next row a word run reads, in st.Row and
// st.Colors, and reports false when none is left, st.Cover then being
// the run's checker dots. The opacity reads come first: the dots' own
// row, then the rows one, two, and three away, the row above before
// the row below. They stop when the dots' row has no checkerBlock
// equal columns (checkerMayPass), so the run has no checker dot, or
// when no block can reach the next distance (checkerReach). The cover
// is then the blocks' (checkerBlocks), and only when a strip block can
// cover a dot they leave (checkerStripsNeeded) do the strip's three
// rows' colors follow, top row first, and the strips' cover
// (checkerStrips). The caller makes each read before it asks for the
// next.
func checkerNextRow(w *checkerWord, st *checkerRead) bool {
	n := st.Next
	st.Next = n + 1
	if n < checkerRows {
		// Read n is at distance d, above for an odd n. A new distance
		// is read only while a block can reach it.
		d := (n + 1) / 2
		if n&1 == 0 {
			st.Row = checkerMid + d
			return true
		}
		if d == 1 && !checkerMayPass(w) {
			return false
		}
		if d == 1 || checkerReach(w, d-1) {
			st.Row = checkerMid - d
			return true
		}
		n = checkerRows
		st.Next = n + 1
	}
	if n == checkerRows {
		st.Cover = checkerBlocks(w)
		if !checkerStripsNeeded(w, st.Cover) {
			return false
		}
	}
	if n < checkerRows+3 {
		st.Row, st.Colors = checkerMid-1+(n-checkerRows), true
		return true
	}
	st.Cover |= checkerStrips(w)
	return false
}

// checkerOpaque sets the opacity of row r's dot at column j of word run
// w.
func checkerOpaque(w *checkerWord, r, j uint32, opaque bool) {
	if opaque {
		w.Op[r] |= uint64(1) << j
	}
}

// checkerColor stores the color of row r's dot at column j of word run
// w, r one of the strip's rows.
func checkerColor(w *checkerWord, r, j uint32, color uint32) {
	w.Col[(r+1-checkerMid)*checkerWordCols+j] = color
}

// checkerNibbleMask is the opaque dots of a 16-color cell row, the row's
// word holding dot 0 in its top nibble: bit m for dot 7-m, a dot opaque
// when its nibble is not 0.
func checkerNibbleMask(row uint32) uint32 {
	x := (row | row>>1 | row>>2 | row>>3) & 0x11111111
	x = (x | x>>3) & 0x03030303
	x = (x | x>>6) & 0x000F000F
	return (x | x>>12) & 0xFF
}

// checkerByteMask is the opaque dots of four 256-color dots, the word
// holding dot 0 in its top byte: bit m for dot 3-m, a dot opaque when
// its byte is not 0.
func checkerByteMask(word uint32) uint32 {
	x := word | word>>4
	x = (x | x>>2) & 0x33333333
	x = (x | x>>1) & 0x01010101
	x = (x | x>>7) & 0x00030003
	return (x | x>>14) & 0x0F
}

// checkerReverse8 is the low 8 bits of v in reverse order.
func checkerReverse8(v uint32) uint32 {
	v = (v&0xF0)>>4 | (v&0x0F)<<4
	v = (v&0xCC)>>2 | (v&0x33)<<2
	return (v&0xAA)>>1 | (v&0x55)<<1
}

// checkerKind is the checker flag of column j of word run w as cover
// gives it: none outside it, a pattern dot where the dots' row is
// opaque, a hole elsewhere.
func checkerKind(w *checkerWord, cover uint64, j uint32) uint32 {
	if cover>>j&1 == 0 {
		return CheckerNone
	}
	if w.Op[checkerMid]>>j&1 != 0 {
		return CheckerPattern
	}
	return CheckerHole
}

// checkerMarkRun writes the flags of word run w's dots, n native dots
// whose first has first sub-dot x at the scale shift, as cover gives
// them (checkerKind), into the record's flag row of a layer's flags,
// the record's flag row being row slot y's at the scale shift, the
// native width width's: four flags at a time where four aligned flags
// are all the run's, one at a time otherwise. It marks the cell of each
// checker dot in the record's row of the side cells, once per cell, and
// with any checker dot the record's row flag 2. Every store of a cell
// or row flag is the same value.
func checkerMarkRun(flags compute.LayerFlags, rowFlags compute.RowFlags, cells compute.SideCells, w *checkerWord, cover uint64, y, width, x int32, shift uint32, n int32) {
	native := x >> shift
	base := uint32((y>>shift)*(width>>shift) + native)
	end := base + uint32(n)
	cellRow := (y >> shift) * SideCellCols(width>>shift)
	marked := int32(-1)
	word := uint32(0)
	for i := int32(0); i < n; i++ {
		kind := checkerKind(w, cover, uint32(i)+checkerMargin)
		if c := (native + i) / CellDots; kind != CheckerNone && c != marked {
			cells[cellRow+c] = 1
			marked = c
		}
		idx := base + uint32(i)
		word = word<<8 | kind
		if group := idx &^ 3; group >= base && group+3 < end {
			if idx&3 == 3 {
				flags.PutU32BE(group, word)
			}
		} else {
			flags.PutU8(idx, uint8(kind))
		}
	}
	if marked >= 0 {
		rowFlags[y>>shift] = 2
	}
}

// patternAt decodes the pattern name at addr: the character number,
// the palette, and the flips.
func patternAt(vram *compute.VDP2VRAM, s *ScreenParams, addr uint32) (charNum, palette uint32, hflip, vflip bool) {
	if s.PNWord1 {
		charNum, palette, hflip, vflip, _, _ = patternName1(s, uint32(vram.U16BE(addr)))
		return
	}
	charNum, palette, hflip, vflip, _, _ = DecodePattern2Word(uint32(vram.U16BE(addr)), uint32(vram.U16BE(addr+2)))
	return
}

// paletteDotColor is a palette-format dot's color for the checker
// rule's one-color test: its palette number above its dot color.
func paletteDotColor(palette, dot uint32) uint32 {
	return palette<<11 | dot
}

// cellDotOpaque reports whether dot (dotX, dotY) of the character
// charNum, flipped as given, with palette number palette, is opaque, by
// the dot data alone, as the cell spans judge it, and its color for the
// checker rule's one-color test (paletteDotColor, or the RGB data).
func cellDotOpaque(vram *compute.VDP2VRAM, s *ScreenParams, charNum, palette uint32, hflip, vflip bool, dotX, dotY int32) (bool, uint32) {
	cellAddr, dx, dy := cellOrigin(s, charNum, hflip, vflip, dotX, dotY)
	return cellDotAt(vram, s, palette, cellAddr, dx, dy)
}

// cellDotAt is cellDotOpaque for dot (dx, dy) of the cell at cellAddr,
// the flips and sub-cell already applied (cellOrigin).
func cellDotAt(vram *compute.VDP2VRAM, s *ScreenParams, palette, cellAddr uint32, dx, dy int32) (bool, uint32) {
	switch s.ColorMode {
	case 0:
		dot := CellDot4(vram, cellAddr, dx, dy)
		return !paletteDotTransparent(dot, s.TranspOff), paletteDotColor(palette, dot)
	case 1:
		dot := CellDot8(vram, cellAddr, dx, dy)
		return !paletteDotTransparent(dot, s.TranspOff), paletteDotColor(palette, dot)
	case 2:
		dot := CellDot16(vram, cellAddr, dx, dy) & 0x07FF
		return !paletteDotTransparent(dot, s.TranspOff), dot
	case 3:
		raw := CellDot16(vram, cellAddr, dx, dy)
		return !rgb15Transparent(raw, s.TranspOff), raw
	}
	rgb, opaque := CellDot32(vram, cellAddr, dx, dy)
	return !rgb24Transparent(opaque, s.TranspOff), rgb
}

// bitmapDotOpaque reports whether dot dot of the bitmap at base is
// opaque, by the dot data alone, as the bitmap spans judge it, and its
// color as cellDotOpaque gives it.
func bitmapDotOpaque(vram *compute.VDP2VRAM, s *ScreenParams, base, dot uint32) (bool, uint32) {
	switch s.ColorMode {
	case 0:
		d := BitmapDot4(vram, base, dot)
		return !paletteDotTransparent(d, s.TranspOff), paletteDotColor(s.BmpPalette, d)
	case 1:
		d := BitmapDot8(vram, base, dot)
		return !paletteDotTransparent(d, s.TranspOff), paletteDotColor(s.BmpPalette, d)
	case 2:
		d := BitmapDot16(vram, base, dot) & 0x07FF
		return !paletteDotTransparent(d, s.TranspOff), d
	case 3:
		raw := BitmapDot16(vram, base, dot)
		return !rgb15Transparent(raw, s.TranspOff), raw
	}
	rgb, opaque := BitmapDot32(vram, base, dot)
	return !rgb24Transparent(opaque, s.TranspOff), rgb
}

// wrapPos is v modulo n, not negative.
func wrapPos(v, n int32) int32 {
	return ((v % n) + n) % n
}

// checkerCellLoad decodes the pattern name at addr into cell's cache
// for cell (cx, cy) under parameter sets sets.
func checkerCellLoad(vram *compute.VDP2VRAM, s *ScreenParams, cell *checkerCell, addr uint32, cx, cy, sets int32) {
	charNum, palette, hflip, vflip := patternAt(vram, s, addr)
	cell.Valid, cell.CX, cell.CY, cell.Sets = true, cx, cy, sets
	cell.Char, cell.Pal, cell.HFlip, cell.VFlip = charNum, palette, hflip, vflip
}

// nbgBitmapOpaque reports whether source dot (sx, sy) of a bitmap-mode
// normal scroll screen's row is opaque, wrapped as the span wraps it:
// the column to the bitmap's width except in the 16.7M-color mode,
// which reads linearly, and the row to its height, both powers of two;
// and its color.
func nbgBitmapOpaque(vram *compute.VDP2VRAM, p *NBGParams, sx, sy int32) (bool, uint32) {
	bmpW := p.Screen.BmpWidth
	if p.Screen.ColorMode != 4 {
		sx &= bmpW - 1
	}
	sy &= p.Screen.BmpHeight - 1
	return bitmapDotOpaque(vram, &p.Screen, p.MapOffset*0x20000, uint32(sy*bmpW+sx))
}

// rbgCellOpaque reports whether map dot (mapX, mapY) of a cell-mode
// rotation scroll screen's row is opaque under parameter set rp, whose
// page count is set pages's, the native screen dot (sx, sy) the dot
// shows at: past the display area or the map it follows the screen-over
// mode, transparent, wrapped, or the screen-over pattern at the screen
// dot, as the span does; and its color (cellDotOpaque). A dot in the
// cell of cell's cache under the same sets reads only the dot.
func rbgCellOpaque(vram *compute.VDP2VRAM, p *RBGParams, g *rbgMapGeom, cell *checkerCell, rp, pages, mapX, mapY, sx, sy int32) (bool, uint32) {
	charPx := p.Screen.CharPx
	screenOver := p.Param[rp&1].ScreenOver
	totalPixH, totalPixV := p.Param[rp&1].TotalPixH, p.Param[rp&1].TotalPixV
	if screenOver == 3 {
		if mapX < 0 || mapX >= screenOverArea || mapY < 0 || mapY >= screenOverArea {
			return false, 0
		}
	} else if mapX < 0 || mapX >= totalPixH || mapY < 0 || mapY >= totalPixV {
		switch screenOver {
		case 0:
			mapX, mapY = wrapPos(mapX, totalPixH), wrapPos(mapY, totalPixV)
		case 1:
			charNum, palette, hflip, vflip, _, _ := patternName1(&p.Screen, p.Param[pages&1].OVPNR)
			return cellDotOpaque(vram, &p.Screen, charNum, palette, hflip, vflip, wrapPos(sx, charPx), wrapPos(sy, charPx))
		default:
			return false, 0
		}
	}
	cx, cy := mapX>>g.CharShift, mapY>>g.CharShift
	sets := rp&1 | (pages&1)<<1
	if !cell.Valid || cell.CX != cx || cell.CY != cy || cell.Sets != sets {
		checkerCellLoad(vram, &p.Screen, cell, rbgPatternAddr(p, g, rp, pages, cx, cy), cx, cy, sets)
	}
	return cellDotOpaque(vram, &p.Screen, cell.Char, cell.Pal, cell.HFlip, cell.VFlip, mapX&(charPx-1), mapY&(charPx-1))
}

// rbgBitmapOpaque reports whether map dot (mapX, mapY) of a
// bitmap-mode rotation scroll screen's row is opaque under parameter
// set rp, following the screen-over mode as the span does, the
// bitmap's sizes powers of two, and its color.
func rbgBitmapOpaque(vram *compute.VDP2VRAM, p *RBGParams, rp, mapX, mapY int32) (bool, uint32) {
	bmpW, bmpH := p.Screen.BmpWidth, p.Screen.BmpHeight
	screenOver := p.Param[rp&1].ScreenOver
	if screenOver == 3 && (mapX < 0 || mapX >= screenOverArea || mapY < 0 || mapY >= screenOverArea) {
		return false, 0
	}
	if mapX < 0 || mapX >= bmpW || mapY < 0 || mapY >= bmpH {
		if screenOver != 0 && screenOver != 3 {
			return false, 0
		}
		mapX, mapY = mapX&(bmpW-1), mapY&(bmpH-1)
	}
	return bitmapDotOpaque(vram, &p.Screen, p.Param[rp&1].BitmapBase, uint32(mapY*bmpW+mapX))
}

// nbgFracBits is the fraction bits of a normal scroll screen row's
// source positions: 8, and the scale shift's.
func nbgFracBits(p *NBGParams) uint32 {
	return 8 + p.Screen.ScaleShift
}

// nbgSourceX is the integer source column of scaled dot ex of a normal
// scroll screen's row, the row's fraction bits being fracBits
// (nbgFracBits): the row's scroll plus ex increments.
func nbgSourceX(p *NBGParams, ex int32, fracBits uint32) int32 {
	return (p.LineScrollXFP + ex*p.LineIncXFP) >> fracBits
}

// nbgCellScrollY is the vertical cell scroll offset of scaled dot ex's
// cell column of a cell-mode normal scroll screen's row at scale shift
// shift, at the row's source row precision.
func nbgCellScrollY(vram *compute.VDP2VRAM, p *NBGParams, ex int32, shift uint32) int32 {
	vcOff := p.VCSCTableAddr + uint32(ex>>(3+shift))*p.VCSCStride
	return (int32(vram.U16BE(vcOff)&0x07FF)<<8 | int32(vram.U16BE(vcOff+2)>>8)) << shift
}

// NBGCellSourceY is the integer source row of scaled dot ex of a
// cell-mode normal scroll screen's row: the row's source row plus,
// with vertical cell scroll, the offset of the dot's cell column. The
// host's checker test (core) reads a native row's columns through it.
func NBGCellSourceY(vram *compute.VDP2VRAM, p *NBGParams, ex int32) int32 {
	syFP := p.BaseSyFP
	if p.VCSCEnabled {
		syFP += nbgCellScrollY(vram, p, ex, p.Screen.ScaleShift)
	}
	return syFP >> nbgFracBits(p)
}

// checkerFirst is the first native dot's first sub-dot at or after x0,
// at the scale shift.
func checkerFirst(x0 int32, shift uint32) int32 {
	n := int32(1) << shift
	return (x0 + n - 1) &^ (n - 1)
}

// checkerRowDy is row r's distance down from the dots' row.
func checkerRowDy(r uint32) int32 {
	return int32(r) - checkerMid
}

// checkerCellRun reads n columns of row r of word run w from column j,
// their opacity, or with colors set their colors (checkerOpaque,
// checkerColor): dots dotX to dotX+n-1 of row dotY of the cell in
// cell's cache, all in one CellDots-wide cell of the character, so one
// address and one read of the cell's row serve them all, a flip only
// reversing the order. A 16-color row is one word and a 256-color row
// two, whose opacity is a mask of the row's dots (checkerNibbleMask,
// checkerByteMask) of which the run takes its n; the wider modes and the
// colors read per dot.
func checkerCellRun(vram *compute.VDP2VRAM, s *ScreenParams, cell *checkerCell, w *checkerWord, r, j uint32, dotX, dotY, n int32, colors bool) {
	cellAddr, dx, dy := cellOrigin(s, cell.Char, cell.HFlip, cell.VFlip, dotX, dotY)
	step := int32(1)
	if cell.HFlip {
		step = -1
	}
	if s.ColorMode <= 1 {
		row, hi := vram.U32BE(cellAddr+uint32(dy*4)), uint32(0)
		if s.ColorMode == 1 {
			row, hi = vram.U32BE(cellAddr+uint32(dy*8)), vram.U32BE(cellAddr+uint32(dy*8+4))
		}
		if !colors {
			// g holds bit m for dot 7-m of the cell row.
			g := uint32(0xFF)
			if !s.TranspOff {
				if s.ColorMode == 0 {
					g = checkerNibbleMask(row)
				} else {
					g = checkerByteMask(hi) | checkerByteMask(row)<<4
				}
			}
			bits := checkerReverse8(g) >> uint32(dx)
			if cell.HFlip {
				bits = g >> uint32(7-dx)
			}
			w.Op[r] |= uint64(bits&(uint32(1)<<uint32(n)-1)) << j
			return
		}
		for k := int32(0); k < n; k++ {
			e := dx + step*k
			d := row >> uint32(28-4*e) & 0x0F
			if s.ColorMode == 1 {
				word := row
				if e >= 4 {
					e, word = e-4, hi
				}
				d = word >> uint32(24-8*e) & 0xFF
			}
			checkerColor(w, r, j+uint32(k), paletteDotColor(cell.Pal, d))
		}
		return
	}
	for k := int32(0); k < n; k++ {
		opaque, color := cellDotAt(vram, s, cell.Pal, cellAddr, dx+step*k, dy)
		if colors {
			checkerColor(w, r, j+uint32(k), color)
		} else {
			checkerOpaque(w, r, j+uint32(k), opaque)
		}
	}
}

// checkerPut stores row r's dot at column j of word run w: its color
// with colors set, its opacity otherwise.
func checkerPut(w *checkerWord, r, j uint32, opaque bool, color uint32, colors bool) {
	if colors {
		checkerColor(w, r, j, color)
		return
	}
	checkerOpaque(w, r, j, opaque)
}

// nbgCellFill reads row r of word run w of a cell-mode normal scroll
// screen, its opacity or with colors set its colors, source columns
// from base, the dots' source row sy, a CellDots-wide cell's row at a
// time (checkerCellRun). The map wraps at a multiple of the cell
// width, so no run crosses it.
func nbgCellFill(vram *compute.VDP2VRAM, p *NBGParams, cell *checkerCell, w *checkerWord, base, sy int32, r uint32, colors bool) {
	y := (sy + checkerRowDy(r)) & (2*p.PlaneSizeV - 1)
	cy := y >> p.CharShift
	mask := p.Screen.CharPx - 1
	for j := uint32(0); j < w.Cols; {
		x := (base + int32(j)) & (2*p.PlaneSizeH - 1)
		cx := x >> p.CharShift
		if !cell.Valid || cell.CX != cx || cell.CY != cy || cell.Sets != 0 {
			checkerCellLoad(vram, &p.Screen, cell, nbgPatternAddr(p, cx, cy), cx, cy, 0)
		}
		n := min(CellDots-(x&(CellDots-1)), int32(w.Cols-j))
		checkerCellRun(vram, &p.Screen, cell, w, r, j, x&mask, y&mask, n, colors)
		j += uint32(n)
	}
}

// nbgBitmapFill is nbgCellFill for a bitmap-mode normal scroll screen.
func nbgBitmapFill(vram *compute.VDP2VRAM, p *NBGParams, w *checkerWord, base, sy int32, r uint32, colors bool) {
	for j := uint32(0); j < w.Cols; j++ {
		opaque, color := nbgBitmapOpaque(vram, p, base+int32(j), sy+checkerRowDy(r))
		checkerPut(w, r, j, opaque, color, colors)
	}
}

// rbgCellFill is nbgCellFill for a cell-mode rotation scroll screen
// under parameter set rp, whose page count is set pages's: map columns
// from base in map row mapY, shown at native screen columns from nbase
// on displayed line dispY.
func rbgCellFill(vram *compute.VDP2VRAM, p *RBGParams, g *rbgMapGeom, cell *checkerCell, w *checkerWord, rp, pages, base, mapY, nbase, dispY int32, r uint32, colors bool) {
	dy := checkerRowDy(r)
	y := mapY + dy
	charPx := p.Screen.CharPx
	sets := rp&1 | (pages&1)<<1
	for j := uint32(0); j < w.Cols; {
		x := base + int32(j)
		end := rbgCheckerMapEnd(p, rp, x, y)
		if end <= x {
			opaque, color := rbgCellOpaque(vram, p, g, cell, rp, pages, x, y, nbase+int32(j), dispY+dy)
			checkerPut(w, r, j, opaque, color, colors)
			j++
			continue
		}
		cx, cy := x>>g.CharShift, y>>g.CharShift
		if !cell.Valid || cell.CX != cx || cell.CY != cy || cell.Sets != sets {
			checkerCellLoad(vram, &p.Screen, cell, rbgPatternAddr(p, g, rp, pages, cx, cy), cx, cy, sets)
		}
		n := min(CellDots-(x&(CellDots-1)), int32(w.Cols-j), end-x)
		checkerCellRun(vram, &p.Screen, cell, w, r, j, x&(charPx-1), y&(charPx-1), n, colors)
		j += uint32(n)
	}
}

// rbgCheckerMapEnd is the map column past the last one from map dot
// (x, y) of a rotation scroll screen's row under parameter set rp that
// reads the map directly, x itself when it does not: inside the
// display area under screen-over mode 3, inside the map otherwise
// (rbgCellOpaque).
func rbgCheckerMapEnd(p *RBGParams, rp, x, y int32) int32 {
	limitX, limitY := p.Param[rp&1].TotalPixH, p.Param[rp&1].TotalPixV
	if p.Param[rp&1].ScreenOver == 3 {
		limitX, limitY = screenOverArea, screenOverArea
	}
	if x < 0 || x >= limitX || y < 0 || y >= limitY {
		return x
	}
	return limitX
}

// rbgBitmapFill is rbgCellFill for a bitmap-mode rotation scroll
// screen.
func rbgBitmapFill(vram *compute.VDP2VRAM, p *RBGParams, w *checkerWord, rp, base, mapY int32, r uint32, colors bool) {
	for j := uint32(0); j < w.Cols; j++ {
		opaque, color := rbgBitmapOpaque(vram, p, rp, base+int32(j), mapY+checkerRowDy(r))
		checkerPut(w, r, j, opaque, color, colors)
	}
}

// The run of a checker word: up to CheckerWordDots native dots whose
// source dots are adjacent in one source row. A row's source column is
// the floor of an affine function of the dot, so when the last dot's
// column is the first's plus their distance, every column between is
// too: from f(0) = s and f(c) = s + c for f(k) = floor(a + b k), every k
// between has f(k) = s + k whatever b. Where the last dot's column
// differs, the dots are checked one at a time.

// checkerRunLimit is the most native dots a run from first sub-dot x
// before x1 can take at the scale shift: CheckerWordDots or the dots
// left.
func checkerRunLimit(x, x1 int32, shift uint32) int32 {
	n := int32(1) << shift
	return min(int32(CheckerWordDots), (x1-x+n-1)>>shift)
}

// nbgCheckerRun is the native dots of the run from first sub-dot x of a
// normal scroll screen's row before x1, the first's source column sx0
// and source row sy (checkerRunLimit): the dots whose source columns
// step one from sx0 and, with cellScroll set, whose source rows are sy.
// Vertical cell scroll changes the source row only at a screen cell's
// first dot, so the row is checked there.
func nbgCheckerRun(vram *compute.VDP2VRAM, p *NBGParams, x, x1, sx0, sy int32, fracBits uint32, cellScroll bool) int32 {
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	limit := checkerRunLimit(x, x1, shift)
	cnt := limit
	if cellScroll {
		cnt = min(CellDots-(x>>shift)&(CellDots-1), limit)
		for cnt < limit && NBGCellSourceY(vram, p, x+cnt*n) == sy {
			cnt = min(cnt+CellDots, limit)
		}
	}
	if nbgSourceX(p, x+(cnt-1)*n, fracBits) == sx0+cnt-1 {
		return cnt
	}
	k := int32(1)
	for k < cnt && nbgSourceX(p, x+k*n, fracBits) == sx0+k {
		k++
	}
	return k
}

// rbgCheckerRun is the native dots of the run from first sub-dot x of a
// rotation scroll screen's row before x1 (checkerRunLimit), the first's
// parameter set sel, page set pages, and map dot (mapX, mapY): the dots
// whose map columns step one from mapX in map row mapY under the same
// sets (rbgDot). With one parameter set and no coefficient table the
// map column is the floor of an affine function of the dot and the row
// and sets do not change, so the last dot is checked alone; under the
// window mode each dot is checked.
func rbgCheckerRun(vram *compute.VDP2VRAM, cram *compute.CRAM, lcb compute.LineColor, p *RBGParams, x, x1, sel, pages, mapX, mapY int32) int32 {
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	row := uint32(p.Y * p.Width)
	limit := checkerRunLimit(x, x1, shift)
	if p.RPMode < 2 && !p.Param[p.RPMode&1].CoefEn {
		xn := x + (limit-1)*n
		s, pg, mx, my, _ := rbgDot(vram, cram, lcb, p, row+uint32(xn), xn, int64(xn))
		if s == sel && pg == pages && mx == mapX+limit-1 && my == mapY {
			return limit
		}
	}
	cnt := int32(1)
	for cnt < limit {
		xn := x + cnt*n
		s, pg, mx, my, _ := rbgDot(vram, cram, lcb, p, row+uint32(xn), xn, int64(xn))
		if s != sel || pg != pages || mx != mapX+cnt || my != mapY {
			break
		}
		cnt++
	}
	return cnt
}

// checkerRunStart sets up word run w for cnt native dots whose first
// source column is sx0 in source row sy, and reports the source column
// its first column reads.
func checkerRunStart(w *checkerWord, cnt, sx0, sy int32) int32 {
	base := sx0 - checkerMargin
	w.Cols = uint32(cnt) + 2*checkerMargin
	w.Par = uint32(base+sy) & 1
	return base
}

// CheckerNBGCell runs checker detection on the native dots of a
// cell-mode normal scroll screen's row whose first sub-dot is in
// [x0, x1), when the row has it on (ScreenParams.Checker), marking each
// native dot's flag and, for a checker dot, its cell in its record's
// row of the side cells and its record's row flag (checkerMarkRun). It
// takes runs of up to CheckerWordDots native dots whose source dots are
// adjacent in one source row (nbgCheckerRun): the host turns detection
// on only without mosaic and at a step of one source dot per native
// dot, so a run ends only at a word's end or where vertical cell scroll
// changes the source row. A run reads the rows checkerNextRow names,
// one at a time, and marks the cover it leaves. Entry point: the
// software renderer calls it per row after the row's span, the GPU per
// word at the scale.
func CheckerNBGCell(vram *compute.VDP2VRAM, flags compute.LayerFlags, rowFlags compute.RowFlags, cells compute.SideCells, p *NBGParams, x0, x1 int32) {
	if !p.Screen.Checker {
		return
	}
	var cell checkerCell
	fracBits := nbgFracBits(p)
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	x := checkerFirst(x0, shift)
	for x < x1 {
		sx0, sy := nbgSourceX(p, x, fracBits), NBGCellSourceY(vram, p, x)
		cnt := nbgCheckerRun(vram, p, x, x1, sx0, sy, fracBits, p.VCSCEnabled)
		var w checkerWord
		base := checkerRunStart(&w, cnt, sx0, sy)
		var st checkerRead
		for checkerNextRow(&w, &st) {
			nbgCellFill(vram, p, &cell, &w, base, sy, st.Row, st.Colors)
		}
		checkerMarkRun(flags, rowFlags, cells, &w, st.Cover, p.Y, p.Width, x, shift, cnt)
		x += cnt * n
	}
}

// CheckerNBGBitmap is CheckerNBGCell for a bitmap-mode normal scroll
// screen, whose row reads one bitmap row. Entry point.
func CheckerNBGBitmap(vram *compute.VDP2VRAM, flags compute.LayerFlags, rowFlags compute.RowFlags, cells compute.SideCells, p *NBGParams, x0, x1 int32) {
	if !p.Screen.Checker {
		return
	}
	fracBits := nbgFracBits(p)
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	sy := p.BmpSy
	x := checkerFirst(x0, shift)
	for x < x1 {
		sx0 := nbgSourceX(p, x, fracBits)
		cnt := nbgCheckerRun(vram, p, x, x1, sx0, sy, fracBits, false)
		var w checkerWord
		base := checkerRunStart(&w, cnt, sx0, sy)
		var st checkerRead
		for checkerNextRow(&w, &st) {
			nbgBitmapFill(vram, p, &w, base, sy, st.Row, st.Colors)
		}
		checkerMarkRun(flags, rowFlags, cells, &w, st.Cover, p.Y, p.Width, x, shift, cnt)
		x += cnt * n
	}
}

// CheckerRBGCell is CheckerNBGCell for a cell-mode rotation scroll
// screen, each dot's map position from rbgDot. The host turns
// detection on only without mosaic, hi-res step sharing, or a
// coefficient table, and at a step of one map dot across per native
// dot, so a dot's rotation column is its own, no coefficient makes it
// transparent or writes its line color, and a run ends only at a
// word's end or where the window mode changes the parameter sets.
// Entry point.
func CheckerRBGCell(vram *compute.VDP2VRAM, cram *compute.CRAM, lcb compute.LineColor, flags compute.LayerFlags, rowFlags compute.RowFlags, cells compute.SideCells, p *RBGParams, x0, x1 int32) {
	if !p.Screen.Checker {
		return
	}
	var g rbgMapGeom
	var cell checkerCell
	rbgCheckerGeom(&g, p)
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	row := uint32(p.Y * p.Width)
	x := checkerFirst(x0, shift)
	for x < x1 {
		sel, pages, mapX, mapY, _ := rbgDot(vram, cram, lcb, p, row+uint32(x), x, int64(x))
		cnt := rbgCheckerRun(vram, cram, lcb, p, x, x1, sel, pages, mapX, mapY)
		var w checkerWord
		base := checkerRunStart(&w, cnt, mapX, mapY)
		nbase := x>>shift - checkerMargin
		var st checkerRead
		for checkerNextRow(&w, &st) {
			rbgCellFill(vram, p, &g, &cell, &w, sel&1, pages, base, mapY, nbase, p.DispY, st.Row, st.Colors)
		}
		checkerMarkRun(flags, rowFlags, cells, &w, st.Cover, p.Y, p.Width, x, shift, cnt)
		x += cnt * n
	}
}

// CheckerRBGBitmap is CheckerRBGCell for a bitmap-mode rotation scroll
// screen. Entry point.
func CheckerRBGBitmap(vram *compute.VDP2VRAM, cram *compute.CRAM, lcb compute.LineColor, flags compute.LayerFlags, rowFlags compute.RowFlags, cells compute.SideCells, p *RBGParams, x0, x1 int32) {
	if !p.Screen.Checker {
		return
	}
	shift := p.Screen.ScaleShift
	n := int32(1) << shift
	row := uint32(p.Y * p.Width)
	x := checkerFirst(x0, shift)
	for x < x1 {
		sel, pages, mapX, mapY, _ := rbgDot(vram, cram, lcb, p, row+uint32(x), x, int64(x))
		cnt := rbgCheckerRun(vram, cram, lcb, p, x, x1, sel, pages, mapX, mapY)
		var w checkerWord
		base := checkerRunStart(&w, cnt, mapX, mapY)
		var st checkerRead
		for checkerNextRow(&w, &st) {
			rbgBitmapFill(vram, p, &w, sel&1, base, mapY, st.Row, st.Colors)
		}
		checkerMarkRun(flags, rowFlags, cells, &w, st.Cover, p.Y, p.Width, x, shift, cnt)
		x += cnt * n
	}
}
