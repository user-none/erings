// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/core/compute/screen"
)

// The enhancements: the options that change the output from the
// native picture, which only the enhanced renderers apply. The
// accurate renderers at native resolution are the base and render
// with every enhancement off; the enhanced renderers are selected
// whenever any enhancement is on, including at 1x, and read the
// configuration from the VDP2's enhancement state, which the emulator
// sets before it opens a renderer. The shared derivation code the two
// enhanced renderers run (the row derivation here, the op derivation
// in renderer_enhanced.go) carries the enhancement logic; each
// renderer keeps only where the derived records and ops go and when
// its VDP1 ops execute.

// enhanceConfig is the enhancement configuration: the scale shift,
// log2 of the scale N the frame renders at (0 native), whether
// deinterlacing is on, which renders both parities of each field under
// double-density interlace, and mesh transparency's two parts, which
// show a 50% checker as a blend of it and what it covers: meshVDP1 for
// VDP1 mesh draws (the doubled pair, the side samples, and the rows
// that reach them), meshVDP2 for VDP2 checkers (detection, the flags,
// and the builder). The second composite serves both. The public
// option sets both. Expanded color has two parts as well: expandRange
// spreads the VDP2's 5-bit color sources over the full 8-bit range,
// and wideVDP1 keeps 8-bit colors for the VDP1's color calculation
// draws, which the VDP2 reads in place of their 5-bit pixels. The
// wide colors use the full range, so wideVDP1 is meant to run with
// expandRange. The public option sets both.
type enhanceConfig struct {
	shift       uint32
	deinterlace bool
	meshVDP1    bool
	meshVDP2    bool
	expandRange bool
	wideVDP1    bool
}

// mesh reports whether either part of mesh transparency is on, which
// the second composite and its row flags serve.
func (c enhanceConfig) mesh() bool { return c.meshVDP1 || c.meshVDP2 }

// enabled reports whether any enhancement is on, which selects the
// enhanced renderers.
func (c enhanceConfig) enabled() bool {
	return c.shift != 0 || c.deinterlace || c.mesh() || c.expandRange || c.wideVDP1
}

// fbHalfLayout is the layout of one half of the renderer-owned VDP1
// pair, by physical index. A native half mirrors the CPU buffer row
// for row. A doubled half holds both DIL parities of a field drawn with
// DIE on under effective LSMD=3 with deinterlacing on: doubled row
// 2r + dil is the CPU buffer's row r, and 2r + 1 - dil is the other
// parity's row r. dil is the DIL parity the field drew with.
type fbHalfLayout struct {
	doubled bool
	dil     int
}

// enhanceState is the VDP2's enhancement state: the configuration the
// emulator set, and the layout of each half of the renderer-owned pair
// as the renderer's frame start last recorded it (beginField).
// pairDoubled is set at the session's first doubled half and doubles
// the pair, stamps, and heads from then on (rowFactor). rowsDoubled is
// set at the first frame with two records per line and doubles the row
// stores from then on (maxRowSlots). A game that never draws a doubled
// half or never shows double-density interlace keeps the native sizes.
// meshActive is set at the session's first mesh entry with mesh
// transparency on (opTake.next) and doubles the pair and the stamps
// from then on (sampleFactor): each pair half holds the side samples in
// its upper half and the stamps hold the mesh stamps in theirs. A game
// that never draws a mesh keeps the sizes it had. wideActive is set at
// the session's first entry wideOp accepts with expanded color on
// (opTake.next): the renderers allocate the color and tag planes and
// the erase counts from then on, and advance the counts at each erase.
// A game that never draws a color calculation op allocates none.
//
// side is, per half by physical index, the tiles of the half's pixels
// that can have their main and side samples apart (sideTiles), and
// frameSide its value at the frame start with the tiles the meshes
// taken since have marked (trackSide), which the frame's composite
// reads.
type enhanceState struct {
	cfg         enhanceConfig
	half        [2]fbHalfLayout
	pairDoubled bool
	rowsDoubled bool
	meshActive  bool
	wideActive  bool
	side        [2]sideTiles
	frameSide   [2]sideTiles
	checkPrev   [2]checkerPrev
}

// checkerOrigin is a layer row's source mapping for the checker
// detection's one-to-one test (checkerRows): mapped when the row maps
// source dots one to one onto native dots, and then the source column
// at native dot 0, the source row, and the vertical cell scroll table
// the row reads (0 without one). wrap is the source row count a bitmap
// row wraps at, 0 for a row that does not wrap.
type checkerOrigin struct {
	mapped bool
	sx, sy int32
	wrap   int32
	vcsc   uint32
}

// checkerNoLine is a checkerPrev line no field line follows, so the
// next line derived has no previous line.
const checkerNoLine = -2

// checkerPrev is the previous field line's origins of one record kind,
// the row's or the sibling's (deriveRows), by layer: y is the field
// line they are of, checkerNoLine for none.
type checkerPrev struct {
	y      int
	layers [6]checkerOrigin
}

// The side tiles' geometry: a tile is sideTileDots native dots on each
// axis, a cell, and the map holds sideTileCols by sideTileRows tiles,
// 1024 native columns, the widest frame buffer's, by 1024 physical
// native rows, the tallest half's under double interlace's doubled
// rows. A tile row is sideTileWords words of bits, bit t&63 of word
// t>>6 for tile column t.
const (
	sideTileShift = 3
	sideTileDots  = 1 << sideTileShift
	sideTileCols  = 128
	sideTileRows  = 128
	sideTileWords = sideTileCols / 64
)

// sideTiles is the tiles of a pair half's pixels whose main and side
// samples can be apart, by the half's physical rows and columns at the
// scale, a tile sideTileDots native dots on each axis; set is false
// when no tile is marked. Only a mesh entry makes a pixel's samples
// differ, so a mesh marks the tiles its box touches (trackSide). An
// erase writes both samples, so one clears the tiles it covers whole,
// and a resync and the activation, which leave every pixel's samples
// equal, clear them all. Any other entry or CPU write leaves them as
// they are, a superset when one made samples equal again.
type sideTiles struct {
	rows [sideTileRows][sideTileWords]uint64
	set  bool
}

// sideTileBits is the bits of tile columns lo through hi of a tile row,
// both inside the map.
func sideTileBits(lo, hi int32) (b [sideTileWords]uint64) {
	for w := range b {
		from, to := max(lo, int32(w)*64), min(hi, int32(w)*64+63)
		if from <= to {
			b[w] = ^uint64(0) >> uint32(63-(to-from)) << uint32(from-int32(w)*64)
		}
	}
	return b
}

// mark marks the tiles touching [x0, x1] by [y0, y1], inclusive, in
// physical rows and columns at scale shift shift, the parts past the
// map dropped.
func (t *sideTiles) mark(x0, y0, x1, y1 int32, shift uint32) {
	s := sideTileShift + shift
	tx0, ty0 := max(x0, 0)>>s, max(y0, 0)>>s
	tx1, ty1 := min(x1>>s, sideTileCols-1), min(y1>>s, sideTileRows-1)
	if x1 < 0 || y1 < 0 || tx0 > tx1 || ty0 > ty1 {
		return
	}
	bits := sideTileBits(tx0, tx1)
	for y := ty0; y <= ty1; y++ {
		for w := range bits {
			t.rows[y][w] |= bits[w]
		}
	}
	t.set = true
}

// clearInside clears the tiles that [x0, x1] by [y0, y1], inclusive, in
// physical rows and columns at scale shift shift, covers whole.
func (t *sideTiles) clearInside(x0, y0, x1, y1 int32, shift uint32) {
	if !t.set || x1 < 0 || y1 < 0 {
		return
	}
	size := int32(sideTileDots) << shift
	tx0, ty0 := (max(x0, 0)+size-1)/size, (max(y0, 0)+size-1)/size
	tx1, ty1 := min((x1+1)/size-1, sideTileCols-1), min((y1+1)/size-1, sideTileRows-1)
	if tx0 > tx1 || ty0 > ty1 {
		return
	}
	bits := sideTileBits(tx0, tx1)
	for y := ty0; y <= ty1; y++ {
		for w := range bits {
			t.rows[y][w] &^= bits[w]
		}
	}
	t.set = false
	for y := range t.rows {
		for _, b := range t.rows[y] {
			t.set = t.set || b != 0
		}
	}
}

// trackSide updates half h's tiles for the entry op as it is drawn with
// side samples (deriveOp): a mesh marks the tiles of its box, cut to
// its system clip, in physical rows; an erase clears the tiles its
// rectangle covers whole. A mesh marks the frame's tiles (frameSide)
// too: at scale an entry held for its records (opTake) can be taken
// after the frame start into the half the frame displays, and the rows
// composited from then on read its side samples. An erase leaves the
// frame's tiles, which stay a superset.
func (e *enhanceState) trackSide(op *draw.DrawOp, h uint32) {
	t := &e.side[h&1]
	shift := op.Pixel.ScaleShift
	if op.Kind == draw.OpErase {
		t.clearInside(op.X[0], op.Y[0], op.X[2], op.Y[2], shift)
		return
	}
	if op.Pixel.SideMesh == 0 {
		return
	}
	x0, y0, x1, y1, ok := draw.OpBox(op)
	if !ok {
		return
	}
	r0, r1 := draw.PhysicalRow(&op.Pixel, y0), draw.PhysicalRow(&op.Pixel, y1)
	t.mark(x0, r0, x1, r1, shift)
	e.frameSide[h&1].mark(x0, r0, x1, r1, shift)
}

// spriteRowBytes is the bytes per pixel of a sprite row's read: 1 in
// an 8-bit frame buffer, 2 otherwise.
func spriteRowBytes(s *screen.SpriteRow) uint32 {
	if s.Mode == screen.SpriteRead8 || s.Mode == screen.SpriteReadRotated && s.Is8bpp {
		return 1
	}
	return 2
}

// sideReach marks in cells, the cells of a record row of the side cells
// (compute.SideCells), each cell whose dots the composite of the row
// whose record is rec reads from a marked tile of the frame's tiles
// (frameSide) of half h, and reports whether it marked any: for a
// direct read the tiles of its buffer row, a native screen cell reading
// the tile of its first column, the hi-res halving applied, since a
// tile is a cell wide; for a rotated read, whose columns can land
// anywhere, every cell while a tile is marked. Such a row takes the
// second composite for the VDP1's side samples in those cells. It
// leaves the other cells as they are.
func (v *VDP2) sideReach(cells []uint32, rec *lineRecord, h uint32) bool {
	t := &v.enhance.frameSide[h&1]
	if !t.set || !hasComposite(rec) {
		return false
	}
	s := &rec.Comp.SpriteRow
	if s.Width <= 0 {
		return false
	}
	switch s.Mode {
	case screen.SpriteRead16, screen.SpriteRead8:
		row := s.Row / (uint32(s.Width) * spriteRowBytes(s)) >> (sideTileShift + v.enhance.cfg.shift)
		if row >= sideTileRows {
			return false
		}
		halve := uint32(0)
		if s.Mode == screen.SpriteRead16 {
			halve = s.Halve
		}
		bits := &t.rows[row]
		any := false
		for c := range cells {
			if tile := uint32(c) >> halve; tile < sideTileCols && bits[tile>>6]>>(tile&63)&1 != 0 {
				cells[c] = 1
				any = true
			}
		}
		return any
	case screen.SpriteReadRotated:
		for c := range cells {
			cells[c] = 1
		}
		return true
	}
	return false
}

// sideCells stages the second composite inputs of record rec of the row
// slots, whose sub-row records are subs, from its VDP1 decision, the
// one definition both renderers stage by: its row of the side cells
// cells, the union of the sub-rows' cells (sideReach) against half h or
// none when the row reads no half (read false), and its row flag, 1
// when it marked a cell and 0 otherwise. It reports whether it marked
// any. Checker detection adds its cells and row flag later.
func (v *VDP2) sideCells(cells compute.SideCells, rowFlags compute.RowFlags, rec int, subs []lineRecord, h uint32, read bool) bool {
	cols := int(screen.SideCellCols(int32(v.frame.width)))
	row := cells[rec*cols : rec*cols+cols]
	clear(row)
	reach := false
	for i := range subs {
		if read && v.sideReach(row, &subs[i], h) {
			reach = true
		}
	}
	rowFlags[rec] = 0
	if reach {
		rowFlags[rec] = 1
	}
	return reach
}

// sideParams derives into dst the second composite's params of the
// row whose record is rec, placed at row slot slot, whose half's side
// samples start half bytes into its buffer: the first composite's
// params with the layer rows at the slot and the sprite read moved to
// the side samples, a direct read's row by the half and a rotated
// read's row by the half's rows (the half is a whole number of N-row
// blocks). The second composite writes the first's row and bootstrap
// row (screen.CompositeSideSpan). rec is read and dst written once, so
// dst may be memory the CPU only writes.
func sideParams(dst *screen.CompositeParams, rec *lineRecord, half uint32, slot int32) {
	c := rec.Comp
	c.Y = slot
	s := &c.SpriteRow
	if s.Width > 0 {
		switch s.Mode {
		case screen.SpriteRead16, screen.SpriteRead8:
			s.Row += half
		case screen.SpriteReadRotated:
			s.Parity += half / (uint32(s.Width) * spriteRowBytes(s)) >> s.Shift
		}
	}
	*dst = c
}

// checkedLayers is, per layer buffer, whether the layer's checker
// entry detects checkers on the row whose record is rec
// (ScreenParams.Checker): 1 or 0. The builder touches only those
// layers, since a layer whose detection is off writes no flags.
func checkedLayers(rec *lineRecord) (checked [6]uint32, any bool) {
	for i := 0; i < int(rec.NSpans); i++ {
		entry, layer := spanKind(rec.Spans[i])
		on := false
		switch entry {
		case entryNBGCell, entryNBGBitmap:
			on = rec.NBG[layer].Screen.Checker
		case entryRBGCell, entryRBGBitmap:
			on = rec.RBG[layer-screen.LayerRBG0].Screen.Checker
		}
		if on {
			checked[layer] = 1
			any = true
		}
	}
	return checked, any
}

// sideBuildParams is the builder params of the row slot slot of a
// record whose first sub-row is first, at the scale shift with width
// native dots per row: the slot's row, the record's flag row, and the
// layers the first sub-row checked (checkedLayers). It reports whether
// any layer was checked.
func sideBuildParams(dst *screen.SideBuildParams, first *lineRecord, slot int32, shift uint32, width int32) bool {
	checked, any := checkedLayers(first)
	*dst = screen.SideBuildParams{
		Width:     width << shift,
		Slot:      slot,
		FlagRow:   slot >> shift,
		FlagWidth: width,
		Shift:     shift,
		Checked:   checked,
	}
	return any
}

// hasComposite reports whether the row's chain names the composite.
func hasComposite(r *lineRecord) bool {
	for i := 0; i < int(r.NSpans); i++ {
		if entry, _ := spanKind(r.Spans[i]); entry == entryComposite {
			return true
		}
	}
	return false
}

// setEnhance takes the configuration the emulator sets before it opens
// a renderer. Turning deinterlacing off resets the halves to native,
// since an accurate renderer never takes and nothing else would.
// rowsDoubled is kept. maxRowSlots ignores it while deinterlacing is
// off, and turning deinterlacing back on sizes for two records again.
// Turning mesh transparency off clears meshActive, so the next renderer
// opens at the single sizes and activates again at its first mesh.
// Turning expanded color off clears wideActive, so the next renderer
// opens without the planes and activates again at its first color
// calculation entry. The
// renderer opened next fills its pair from the CPU pair, every pixel's
// samples equal, so the side tiles are cleared. The renderer can open
// mid-frame, so the checker detection's previous lines are forgotten:
// the next line derived has none (checkerRows).
func (v *VDP2) setEnhance(cfg enhanceConfig) {
	v.enhance.cfg = cfg
	if !cfg.deinterlace {
		v.enhance.half = [2]fbHalfLayout{}
	}
	if !cfg.meshVDP1 {
		v.enhance.meshActive = false
	}
	if !cfg.wideVDP1 {
		v.enhance.wideActive = false
	}
	v.enhance.side = [2]sideTiles{}
	v.enhance.frameSide = [2]sideTiles{}
	v.enhance.checkPrev = [2]checkerPrev{{y: checkerNoLine}, {y: checkerNoLine}}
}

// latchRecordsPerLine runs at BeginFrame, once the frame's effective
// interlace is latched. The first frame with two records per line
// (recordsPerLine) sets rowsDoubled, which doubles the row stores from
// then on (maxRowSlots), and allocates the sibling record store, so a
// session that never shows double-density interlace with deinterlacing
// on allocates neither. That frame changes the effective interlace
// from the frame before, so BeginFrame marks it resized and the
// renderers grow their row stores at its frame start. The options are
// set before the first frame, so a frame with two records per line
// always follows one without.
func (v *VDP2) latchRecordsPerLine() {
	if v.recordsPerLine() != 2 || v.enhance.rowsDoubled {
		return
	}
	v.enhance.rowsDoubled = true
	if v.rows.siblings == nil {
		v.rows.siblings = make([]lineRecord, rowRecordMax)
	}
}

// pageCopyParams returns the params for copying the CPU's frame buffer
// writes into half h of the pair: the configured scale, the frame
// buffer's width and pixel size, and the half's layout. In a doubled
// half each native row goes to both doubled rows. A CPU write under
// double interlace is the same picture in both buffers, so both
// parities show it, as on hardware. The whole-half copy after a layout
// change (beginField) also fills both parities of the rows the field
// does not draw. Once mesh transparency has activated each byte also
// goes to the side samples (Side), so a CPU write leaves both samples
// equal.
func (v *VDP2) pageCopyParams(v1 *VDP1, h uint32) draw.PageCopyParams {
	p := draw.PageCopyParams{ScaleShift: v.enhance.cfg.shift, FBWidth: uint32(v1.fbWidth()), Is8bpp: v1.is8bpp()}
	if v.enhance.half[h&1].doubled {
		p.Doubled = 1
	}
	if v.enhance.meshActive {
		p.Side = 1
	}
	return p
}

// rowFactor returns the factor the renderer-owned pair, stamps, and
// heads are sized by: 2 once a doubled half has been recorded, 1
// before.
func (v *VDP2) rowFactor() int {
	if v.enhance.pairDoubled {
		return 2
	}
	return 1
}

// sampleFactor returns the factor the renderer-owned pair and stamps
// are sized by for the side samples and the mesh stamps: 2 once mesh
// transparency has activated (meshActive), 1 before.
func (v *VDP2) sampleFactor() int {
	if v.enhance.meshActive {
		return 2
	}
	return 1
}

// beginField runs at an enhanced renderer's frame start, after the
// VDP1 frame change and VDP2.BeginFrame and before the field's first
// tick. It records the draw half's layout from the active FBCR, whose
// DIE and DIL latch at the frame change, and the frame's effective
// interlace. When a half's layout changes, its whole CPU buffer is
// marked written, so the field's first take recopies it in the new
// layout before the field's draws land on it. It returns true at the
// session's first doubled half. The renderer then grows its pair,
// stamps, and heads (rowFactor), and both halves are marked, since the
// grown pair replaces both. A marked half is refilled with its samples
// equal, so its side tiles are cleared, and the tiles as they then
// stand are the frame's (frameSide): the VDP1 does not draw into the
// half the frame displays during it, an entry of it taken later adds
// its marks (trackSide), and an erase of it taken later only clears
// tiles.
func (v *VDP2) beginField(v1 *VDP1) (grow bool) {
	h := v1.physicalBuffer(v1.drawFB)
	l := fbHalfLayout{doubled: v.enhance.cfg.deinterlace && v1.dieEnabled() && v.frame.effIntl == 3}
	if v1.dilOdd() {
		l.dil = 1
	}
	grow = l.doubled && !v.enhance.pairDoubled
	switch {
	case grow:
		v.enhance.pairDoubled = true
		v1.resyncFB()
		v.enhance.side = [2]sideTiles{}
	case l.doubled != v.enhance.half[h].doubled:
		v1.resyncFBHalf(h)
		v.enhance.side[h] = sideTiles{}
	}
	v.enhance.half[h] = l
	v.enhance.frameSide = v.enhance.side
	return grow
}

// opTake takes the VDP1's list entries for a renderer that draws its
// own pair. It yields the entries not yet taken, up to the first whose
// line records are not final (VDP1.opsReady), or all of them at the
// end of the display. At scale a distorted sprite reads the record of
// the line after its last, which the walk writes a tick or two later,
// so it and the entries after it wait. At native nothing waits. With
// derive set, each entry is also derived for an enhanced pair
// (deriveOp). The accurate GPU renderer takes the entries as they are.
// With mesh transparency on, the first drawing entry with mesh set
// activates it (meshActive) and sets activationMesh in activations;
// with expanded color on, the first entry wideOp accepts activates it
// (wideActive) and sets activationWide. The renderer handles the set
// before it draws the entry, each bit by its enhancement's activation
// (doubling its pair and stamps for activationMesh, allocating the
// planes and erase counts for activationWide), and clears it.
type opTake struct {
	v1          *VDP1
	v2          *VDP2
	shift       uint32
	derive      bool
	end         int
	activations uint32
}

// The activations an entry taken can report (opTake.activations):
// mesh transparency's (meshActive) and expanded color's (wideActive).
// A renderer handles them in this order, so an entry activating both
// allocates expanded color's planes at the doubled pair's size.
const (
	activationMesh = 1 << iota
	activationWide
)

// wideOp reports whether the entry op is drawn with expanded color's
// 8-bit colors (draw.PixelParams.Wide): the VDP1 part on and the op a
// color calculation op. The walk sets CC to 0 for 8-bit frame buffers
// and MSB-on, so those ops are never wide, and replace ops and erases
// run as they do without the option.
func wideOp(cfg enhanceConfig, op *draw.DrawOp) bool {
	return cfg.wideVDP1 && op.Kind != draw.OpErase && op.Pixel.CC != 0
}

// wideEraseParams is the rectangle of the derived erase op in erase
// groups (draw.AdvanceEraseCounts) and the groups it covers, the
// threads the advance takes: its native columns and rows, the derived
// rectangle shifted down by the scale shift, rows of a doubled half
// being its doubled rows.
func wideEraseParams(op *draw.DrawOp) (draw.EraseCountParams, int) {
	shift := op.Pixel.ScaleShift
	bytes := int32(2)
	if op.Pixel.Is8bpp {
		bytes = 1
	}
	width := op.Pixel.FBWidth >> shift
	x0, x1 := op.X[0]>>shift, op.X[2]>>shift
	y0, y1 := op.Y[0]>>shift, op.Y[2]>>shift
	if width <= 0 || x0 < 0 || y0 < 0 || x1 < x0 || y1 < y0 {
		return draw.EraseCountParams{}, 0
	}
	g0, g1 := x0*bytes/draw.EraseGroupBytes, x1*bytes/draw.EraseGroupBytes
	p := draw.EraseCountParams{
		Group0:    uint32(g0),
		Groups:    uint32(g1 - g0 + 1),
		Row0:      uint32(y0),
		RowGroups: uint32(width * bytes / draw.EraseGroupBytes),
	}
	return p, int(p.Groups) * int(y1-y0+1)
}

// beginOps starts a take of the entries at the configured scale,
// derived for an enhanced pair when derive is set, every entry when
// all is set.
func (v *VDP2) beginOps(v1 *VDP1, derive, all bool) opTake {
	shift := v.enhance.cfg.shift
	return opTake{v1: v1, v2: v, shift: shift, derive: derive, end: v1.opsReady(!all && shift != 0)}
}

// next takes the next entry: the entry, and its derived form in dst
// when the take derives, or false when the take is done.
func (t *opTake) next(dst *draw.DrawOp) (*draw.DrawOp, bool) {
	v := t.v1
	if v.opsTaken >= t.end {
		return nil, false
	}
	src := &v.ops[v.opsTaken]
	v.opsTaken++
	if t.derive {
		e := &t.v2.enhance
		if e.cfg.meshVDP1 && !e.meshActive && src.Kind != draw.OpErase && src.Pixel.Mesh != 0 {
			e.meshActive = true
			e.side = [2]sideTiles{}
			t.activations |= activationMesh
		}
		wide := wideOp(e.cfg, src)
		if wide && !e.wideActive {
			e.wideActive = true
			t.activations |= activationWide
		}
		deriveOp(dst, src, t.shift, e.half[src.Buffer&1], e.meshActive, wide)
		if e.meshActive {
			e.trackSide(dst, src.Buffer)
		}
	}
	return src, true
}

// recordsPerLine returns the records BeginLine builds per field line:
// 2 (the row's and its sibling's, siblingLineSetup) with deinterlacing
// on under effective LSMD=3, otherwise 1. The NBG mosaic downgrade
// lowers the effective interlace, so it has no sibling.
func (v *VDP2) recordsPerLine() int {
	if v.enhance.cfg.deinterlace && v.frame.effIntl == 3 {
		return 2
	}
	return 1
}

// rowSlots returns the row slots a row of the frame takes: N sub-rows
// per record.
func (v *VDP2) rowSlots() int { return v.recordsPerLine() << v.enhance.cfg.shift }

// maxRowSlots returns the row slots to size row stores and batch slots
// for: two records' worth once a frame has taken two with
// deinterlacing on (latchRecordsPerLine), otherwise one record's.
func (v *VDP2) maxRowSlots() int {
	if v.enhance.cfg.deinterlace && v.enhance.rowsDoubled {
		return 2 << v.enhance.cfg.shift
	}
	return 1 << v.enhance.cfg.shift
}

// deriveRows derives the sub-row records of field line y at the
// configured scale into dst: for each of the line's records, the row's
// and then the sibling's, its N sub-rows in order (scaleRow), so dst
// holds rowSlots() records. With mesh transparency on it turns checker
// detection on for each record's first sub-row (checkerRows), so it
// runs for every field line in order. It reads the rotation state as
// the row's setup left it, so it runs at the row's setup point. The
// caller places the derived records at its row slots (placeRow) when it
// knows them: the software renderer at once, the GPU renderer at the
// upload of the row's batch.
func (v *VDP2) deriveRows(dst []lineRecord, y int) {
	n := 1 << v.enhance.cfg.shift
	for r := range v.recordsPerLine() {
		rec := v.rowRecord(y)
		if r == 1 {
			rec = v.siblingRecord(y)
		}
		for k := range n {
			v.scaleRow(&dst[r*n+k], rec, int32(k))
		}
		if v.enhance.cfg.meshVDP2 {
			v.checkerRows(&dst[r*n], rec, &v.enhance.checkPrev[r], y)
		}
	}
}

// checkerRows turns checker detection on (ScreenParams.Checker) for
// each layer of first, the first sub-row of native record native of
// field line y, whose row maps source dots one to one onto native dots
// and keeps a source checker a screen checker: its origin is mapped
// (nbgCheckerOrigin, rbgCheckerOrigin) and either it steps one source
// row from the previous field line's with the source column's parity
// kept and the same vertical cell scroll table, or there is no previous
// line and the row reads no scroll table. prev holds the record kind's
// previous line and takes this one's.
func (v *VDP2) checkerRows(first, native *lineRecord, prev *checkerPrev, y int) {
	havePrev := prev.y == y-1
	vram := (*compute.VDP2VRAM)(v.vram)
	var cur [6]checkerOrigin
	for i := 0; i < int(native.NSpans); i++ {
		entry, layer := spanKind(native.Spans[i])
		var o checkerOrigin
		var scrolled bool
		var dst *screen.ScreenParams
		switch entry {
		case entryNBGCell, entryNBGBitmap:
			p := &native.NBG[layer]
			o = nbgCheckerOrigin(vram, p, v.frame.lsmd3)
			scrolled = p.LineScrollX || p.LineScrollY || p.VCSCEnabled
			dst = &first.NBG[layer].Screen
		case entryRBGCell, entryRBGBitmap:
			o = rbgCheckerOrigin(&native.RBG[layer-screen.LayerRBG0], v.frame.lsmd3)
			dst = &first.RBG[layer-screen.LayerRBG0].Screen
		default:
			continue
		}
		cur[layer] = o
		if !o.mapped {
			continue
		}
		if !havePrev {
			dst.Checker = !scrolled
			continue
		}
		p := prev.layers[layer]
		step := o.sy - p.sy - 1
		if o.wrap != 0 {
			step %= o.wrap
		}
		dst.Checker = p.mapped && step == 0 && (o.sx-p.sx)&1 == 0 && o.vcsc == p.vcsc
	}
	prev.y, prev.layers = y, cur
}

// nbgCheckerOrigin is the origin of native NBG row p (checkerOrigin):
// mapped at zoom 1 on both axes and in the row's line zoom, without
// mosaic, outside double-density interlace (whose field rows step two
// source rows), and, with vertical cell scroll, for a cell-mode screen
// when every column's offset has the same parity, so the columns keep
// one checker, and never for a bitmap, whose detection reads one
// bitmap row for the whole row (CheckerNBGBitmap).
func nbgCheckerOrigin(vram *compute.VDP2VRAM, p *screen.NBGParams, lsmd3 bool) checkerOrigin {
	if lsmd3 || p.IncXFP != 0x100 || p.IncYFP != 0x100 || p.LineIncXFP != 0x100 || p.MosaicH > 1 || p.MosaicV > 1 {
		return checkerOrigin{}
	}
	o := checkerOrigin{mapped: true, sx: p.LineScrollXFP >> 8, sy: p.BaseSyFP >> 8}
	if p.Screen.Bitmap {
		if p.VCSCEnabled {
			return checkerOrigin{}
		}
		o.sy, o.wrap = p.BmpSy, max(p.Screen.BmpHeight, 1)
		return o
	}
	if p.VCSCEnabled {
		o.vcsc = p.VCSCTableAddr
		parity := int32(-1)
		for c := range screen.SideCellCols(p.Width) {
			sy := screen.NBGCellSourceY(vram, p, c*screen.CellDots)
			if parity >= 0 && sy&1 != parity {
				return checkerOrigin{}
			}
			parity = sy & 1
		}
	}
	return o
}

// rbgCheckerOrigin is the origin of native RBG row p (checkerOrigin):
// mapped when each parameter set the row can use reads no coefficient
// table and has scale 1 and a step of one map dot across and none down
// per screen dot, without mosaic, hi-res step sharing, or
// double-density interlace, and, under the window mode, both sets map
// the row alike. The coefficient switch mode reads the table, so it is
// never mapped.
func rbgCheckerOrigin(p *screen.RBGParams, lsmd3 bool) checkerOrigin {
	if lsmd3 || p.HcntShift != 0 || p.MosaicH > 1 || p.RPMode == 2 {
		return checkerOrigin{}
	}
	sets := [2]bool{p.RPMode == 0 || p.RPMode == 3, p.RPMode == 1 || p.RPMode == 3}
	var o checkerOrigin
	for rp := range sets {
		if !sets[rp] {
			continue
		}
		q := &p.Param[rp]
		if q.CoefEn || q.Kx != 1<<16 || q.Ky != 1<<16 || q.DX != 1<<10 || q.DY != 0 {
			return checkerOrigin{}
		}
		s := checkerOrigin{mapped: true, sx: int32((q.Xsp + q.Xp) >> 10), sy: int32((q.Ysp + q.Yp) >> 10)}
		if o.mapped && s != o {
			return checkerOrigin{}
		}
		o = s
	}
	return o
}
