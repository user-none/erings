// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/core/compute/screen"
)

// enhancedRenderer renders on the walker as the software renderer
// does, at N times the native resolution on both axes (N = 1 <<
// shift): at each row's setup point it derives the row's N sub-row
// records from the VDP2's record (scaleRow), and at the row's render
// point each sub-row renders through the accurate compute functions
// into the renderer's own layer buffers and output frame buffer.
//
// It draws the VDP1 frame buffer into a pair of its own at N times
// each axis while the walk keeps the CPU pair: after the VDP1's tick
// of every line it takes the CPU's frame buffer writes and the list's
// entries appended since its last take, as the GPU renderer does, and
// applies them in order, the writes first, since the tick drew the
// line's entries after the writes landed. A write expands each byte
// to its block (CopyFBPages), and each entry is scaled (scaleOp) and
// drawn in the store pass one at a time in the list's order, the
// walk's own order.
type enhancedRenderer struct {
	vdp2              *VDP2
	vdp1              *VDP1
	shift             uint32
	in                screen.CompositeInputs // its layer and line color buffers, its palette, and the VDP2's VRAM
	palette           compute.Palette        // the VDP2's CRAM decoded per entry, expanded with expanded color on (syncPalette)
	outputFramebuffer compute.Framebuffer
	rows              []lineRecord                   // the current row's sub-row records
	vdp1FB            [2]compute.VDP1FB              // the pair, by physical index
	wideColors        [2]compute.VDP1WideColors      // expanded color's color planes by physical index, once it has activated
	wideTags          [2]compute.VDP1WideTags        // expanded color's tag planes by physical index, once it has activated
	wideCounts        [2]compute.VDP1WideEraseCounts // expanded color's erase counts by physical index, once it has activated
	fbWrites          draw.FBWrites                  // a take's CPU frame buffer write pages
	pages             []uint32                       // a take's pages, reused
	rowFlags          compute.RowFlags               // the records' second composite values, with mesh transparency on
	cells             compute.SideCells              // the cells of the row's records that take the second composite, with mesh transparency on
	side              screen.CompositeParams         // a slot's second composite params (sideParams), reused
	build             screen.SideBuildInputs         // the builder's buffers: the layer rows, the layers' checker flags, the row flags
	buildParams       screen.SideBuildParams         // a slot's builder params (sideBuildParams), reused
}

// newEnhancedRenderer opens the enhanced renderer at the VDP2's
// enhancement configuration: the row store and the layer and line
// color buffers hold the row slots of one line at the bound
// (VDP2.maxRowSlots, grow), the N sub-rows of each of its records,
// the output frame buffer the frame the VDP2 has latched at N times
// each axis, starting black, and the pair the frame buffers at N
// times each axis and the row factor (VDP2.rowFactor). From here
// the VDP1 keeps the CPU's frame buffer writes for the renderer's
// take, every byte of both buffers marked written, so the first take
// expands the whole CPU pair into the pair.
func newEnhancedRenderer(v *VDP2, v1 *VDP1) *enhancedRenderer {
	e := &enhancedRenderer{
		vdp2:  v,
		vdp1:  v1,
		shift: v.enhance.cfg.shift,
		fbWrites: draw.FBWrites{
			Store: new(compute.VDP1PageStore),
			Masks: new(compute.MaskStore),
			Table: new(compute.PageTable),
		},
		pages: make([]uint32, 0, vdp1FBPages),
	}
	s := e.grow()
	for i := range e.vdp1FB {
		e.vdp1FB[i] = make(compute.VDP1FB, s.pairBytes)
	}
	e.allocWide()
	e.in.Sprite = noSpriteFB
	e.in.Palette = &e.palette
	e.in.VRAM = (*compute.VDP2VRAM)(v.vram)
	v.takePaletteChanges()
	e.buildPalette(0, v.cramCacheMask)
	v1.fbWritesTaken = true
	v1.resyncFB()
	return e
}

// buildPalette rebuilds entries lo through hi of the renderer's
// palette from the VDP2's CRAM for the mode the VDP2's cache was built
// for (cramCacheMode), so the two palettes hold the same entries, the
// renderer's expanded with expanded color on.
func (e *enhancedRenderer) buildPalette(lo, hi uint32) {
	v := e.vdp2
	p := screen.PaletteParams{Mode: v.cramCacheMode, ExpandColor: v.enhance.cfg.expandRange}
	cram := (*compute.CRAM)(v.cram)
	for i := lo; i <= hi; i++ {
		screen.BuildPalette(cram, &e.palette, &p, i)
	}
}

// syncPalette rebuilds the palette entries the VDP2 changed since the
// last take (takePaletteChanges).
func (e *enhancedRenderer) syncPalette() {
	if lo, hi, ok := e.vdp2.takePaletteChanges(); ok {
		e.buildPalette(lo, hi)
	}
}

// grow gives the layer, line color, and output frame buffers the
// lengths the latched frame needs, one row slot per sub-row, and
// returns the sizes. The row store first grows to the bound on a
// row's slots (VDP2.maxRowSlots), which the first frame with two
// records per line doubles.
func (e *enhancedRenderer) grow() renderSizes {
	if n := e.vdp2.maxRowSlots(); len(e.rows) < n {
		e.rows = make([]lineRecord, n)
	}
	var s renderSizes
	e.outputFramebuffer, s = growRenderBuffers(e.vdp2, len(e.rows), &e.in, e.outputFramebuffer)
	if cfg := e.vdp2.enhance.cfg; cfg.mesh() {
		if records := pow2(len(e.rows) >> e.shift); len(e.rowFlags) < records {
			e.rowFlags = make(compute.RowFlags, records)
		}
		if cells := pow2(len(e.rows) >> e.shift * int(screen.SideCellCols(int32(e.vdp2.frame.width)))); len(e.cells) < cells {
			e.cells = make(compute.SideCells, cells)
		}
		flags := pow2(len(e.rows) >> e.shift * e.vdp2.frame.width)
		for i := range e.build.Flags {
			if cfg.meshVDP2 && len(e.build.Flags[i]) < flags {
				e.build.Flags[i] = make(compute.LayerFlags, flags)
			}
		}
		e.build.Layers = e.in.Layers
		e.build.RowFlags = e.rowFlags
	}
	return s
}

// beginFrame records the draw half's layout (VDP2.beginField), growing
// the pair at the first doubled half (growPair), grows the buffers
// when BeginFrame latched a new geometry, then blanks the scaled
// displayed rows of the output frame buffer when the VDP2 blanked the
// frame (a geometry change or the display off).
func (e *enhancedRenderer) beginFrame() {
	v := e.vdp2
	if v.beginField(e.vdp1) {
		e.growPair()
	}
	if v.frame.resized {
		e.grow()
	}
	if v.frame.blanked {
		blankFramebuffer(e.outputFramebuffer, (v.DisplayHeight()<<e.shift)*(v.frame.width<<e.shift))
	}
}

// beginLine derives row y's records (deriveRows), places record k at
// row slot k, and writes the inputs no span writes into each slot
// (rowInputs).
func (e *enhancedRenderer) beginLine(y int) {
	v := e.vdp2
	if !v.lineActive {
		return
	}
	n := v.rowSlots()
	v.deriveRows(e.rows[:n], y)
	native := v.rowRecord(y)
	for k := range n {
		placeRow(&e.rows[k], int32(k))
		v.rowInputs(native, &e.in.Layers, &e.in.LineColors, k, y, k&(1<<e.shift-1))
	}
}

// renderLine renders the row's derived records, the sprite layer read
// from the half of the pair the row's VDP1 frame buffer view names by
// physical index, or noSpriteFB when the row has none. With mesh
// transparency on, each record's row of the side cells and its row
// flag take its VDP1 decision (VDP2.sideCells), checker detection adds
// to them, and each slot with a composite runs the second composite
// (screen.CompositeSideSpan), which does nothing for a slot whose
// record's flag is 0 or a cell not marked; a slot whose record can reach
// the VDP1's side samples reads them (sideParams).
func (e *enhancedRenderer) renderLine(int) {
	v := e.vdp2
	if !v.lineActive {
		return
	}
	e.syncPalette()
	e.in.Sprite = noSpriteFB
	h := uint32(0)
	if v.lineFB.data != nil {
		h = e.vdp1.physicalBuffer(v.lineFB.data)
		e.in.Sprite = e.vdp1FB[h]
	}
	e.in.SpriteWideColors, e.in.SpriteWideTags, e.in.SpriteWideEraseCounts = e.wideColors[h], e.wideTags[h], e.wideCounts[h]
	width := int32(v.frame.width) << e.shift
	if !v.enhance.cfg.mesh() {
		for k := range v.rowSlots() {
			v.renderRecord(&e.rows[k], &e.in, &noSideBuild, nil, e.outputFramebuffer, width)
		}
		return
	}
	n := 1 << e.shift
	half := uint32(len(e.in.Sprite)) / 2
	reach := false
	first := 0
	for k := range v.rowSlots() {
		if k&(n-1) == 0 {
			first = k
			reach = v.sideCells(e.cells, e.rowFlags, k>>e.shift, e.rows[k:k+n], h, v.lineFB.data != nil)
		}
		r := &e.rows[k]
		v.renderRecord(r, &e.in, &e.build, e.cells, e.outputFramebuffer, width)
		if !hasComposite(r) {
			continue
		}
		if sideBuildParams(&e.buildParams, &e.rows[first], int32(k), e.shift, int32(v.frame.width)) {
			var st screen.SideBuildState
			screen.BuildSideSpan(&e.build, &e.buildParams, &st, 0, width)
		}
		p := &r.Comp
		if reach {
			sideParams(&e.side, r, half, int32(k))
			p = &e.side
		}
		screen.CompositeSideSpan(&e.in, e.outputFramebuffer, e.rowFlags, e.cells, p, 0, width)
	}
}

// vdp1Line runs after the VDP1's tick of a line: it takes the CPU's
// frame buffer writes and then the list's entries appended since the
// last take, and applies them to the pair in that order.
func (e *enhancedRenderer) vdp1Line(int) {
	e.takeOps(false)
}

// takeOps takes the CPU's frame buffer writes and then the list's
// entries the shared take yields (opTake), in order, and draws each
// derived entry into its half of the pair at once. The CPU writes do
// not wait: each take applies the writes made since the last, so a
// write made while an entry waits lands before the entry's draw. At
// the end of the display, before the list restarts, every entry is
// taken as it stands. Once expanded color has activated, each entry
// draws with its half's planes and erase counts, and each erase
// advances the counts of the groups it covers.
func (e *enhancedRenderer) takeOps(all bool) {
	v, v2 := e.vdp1, e.vdp2
	e.takeFBWrites()
	b := draw.Buffers{VRAM: (*compute.VDP1VRAM)(v.vram), Records: v.lineRecords}
	var op draw.DrawOp
	take := v2.beginOps(v, true, all)
	for _, ok := take.next(&op); ok; _, ok = take.next(&op) {
		if take.activations != 0 {
			a := take.activations
			take.activations = 0
			if a&activationMesh != 0 {
				e.activateMesh()
			}
			if a&activationWide != 0 {
				e.allocWide()
			}
		}
		h := op.Buffer & 1
		b.FB = e.vdp1FB[h]
		b.WideColors, b.WideTags, b.WideEraseCounts = e.wideColors[h], e.wideTags[h], e.wideCounts[h]
		if op.Kind == draw.OpErase {
			draw.EraseRows(b.FB, &op, 0, draw.OpLines(&op))
			if v2.enhance.wideActive {
				p, groups := wideEraseParams(&op)
				for i := range uint32(groups) {
					draw.AdvanceEraseCounts(b.WideEraseCounts, &p, i)
				}
			}
			continue
		}
		draw.Generate(&b, &op, 0, 1)
	}
}

// growPair replaces the pair with halves at the row factor's size, at
// the frame start that recorded the first doubled half, which marked
// every byte of both CPU frame buffers written (VDP2.beginField), so
// the field's first take fills the new halves from the CPU pair
// through the layout mapping.
func (e *enhancedRenderer) growPair() {
	s := e.pairSizes()
	for i := range e.vdp1FB {
		if len(e.vdp1FB[i]) < s.pairBytes {
			e.vdp1FB[i] = make(compute.VDP1FB, s.pairBytes)
		}
	}
	e.allocWide()
}

// pairSizes is bufferSizes for the pair, the row stores' slots, and the
// latched frame.
func (e *enhancedRenderer) pairSizes() renderSizes {
	v := e.vdp2
	return bufferSizes(e.shift, len(e.rows), v.frame.width, v.DisplayHeight(), 0, v.rowFactor(), v.sampleFactor(), v.enhance.wideActive)
}

// allocWide gives expanded color's planes and erase counts, once it has
// activated, the sizes the pair takes (pairSizes), each one shorter
// replaced zeroed: a zeroed tag matches no pixel with the MSB set, so
// every pixel of a new plane reads as its own 5-bit color. Before the
// activation it allocates nothing.
func (e *enhancedRenderer) allocWide() {
	if !e.vdp2.enhance.wideActive {
		return
	}
	s := e.pairSizes()
	for h := range e.wideColors {
		if len(e.wideColors[h])*4 < s.wideColorBytes {
			e.wideColors[h] = make(compute.VDP1WideColors, s.wideColorBytes/4)
			e.wideTags[h] = make(compute.VDP1WideTags, s.wideTagBytes/4)
		}
		if len(e.wideCounts[h]) < s.wideEraseCountWords {
			e.wideCounts[h] = make(compute.VDP1WideEraseCounts, s.wideEraseCountWords)
		}
	}
}

// activateMesh doubles the pair at mesh transparency's activation,
// before the activating entry is drawn: each half is replaced by one
// of twice its size whose lower and upper halves both hold the half's
// pixels, so every pixel's main and side samples start equal. Expanded
// color's planes, once allocated, double the same way, so each side
// sample starts with its main sample's color and tag, and the erase
// counts, which the samples share, are kept.
func (e *enhancedRenderer) activateMesh() {
	for i, old := range e.vdp1FB {
		doubled := make(compute.VDP1FB, 2*len(old))
		copy(doubled, old)
		copy(doubled[len(old):], old)
		e.vdp1FB[i] = doubled
	}
	for h, old := range e.wideColors {
		if old == nil {
			continue
		}
		colors := make(compute.VDP1WideColors, 2*len(old))
		copy(colors, old)
		copy(colors[len(old):], old)
		e.wideColors[h] = colors
		tags := make(compute.VDP1WideTags, 2*len(e.wideTags[h]))
		copy(tags, e.wideTags[h])
		copy(tags[len(e.wideTags[h]):], e.wideTags[h])
		e.wideTags[h] = tags
	}
}

// takeFBWrites takes the pages of each frame buffer the CPU wrote
// since the last take, with the bytes' marks (VDP1.takeFBPages), and
// writes each marked byte into its block of the pair half, the page
// copy params holding the scale, the frame buffer's native width and
// pixel size, and the half's layout (pageCopyParams).
func (e *enhancedRenderer) takeFBWrites() {
	v := e.vdp1
	w := &e.fbWrites
	for h := range e.vdp1FB {
		params := e.vdp2.pageCopyParams(v, uint32(h))
		var slots int
		slots, e.pages = v.takeFBPages(uint32(h), 0, w.Table[:], w.Masks[:], w.Store[:], e.pages)
		for i := range uint32(slots * compute.PageBytes) {
			draw.CopyFBPages(e.vdp1FB[h], w, &params, i)
		}
	}
}

// endDisplay takes the entries still waiting; the VDP1's list
// restarts right after the display, every entry of it taken.
func (e *enhancedRenderer) endDisplay() {
	e.takeOps(true)
}

func (e *enhancedRenderer) endFrame() {}

// syncPair does nothing: the walk keeps the CPU pair.
func (e *enhancedRenderer) syncPair(int) {}

func (e *enhancedRenderer) err() error { return nil }

// close stops the VDP1 keeping the CPU's frame buffer writes.
func (e *enhancedRenderer) close() { e.vdp1.fbWritesTaken = false }

func (e *enhancedRenderer) backend() string { return softwareBackend }

func (e *enhancedRenderer) device() string { return "" }

// framebuffer is the renderer's output frame buffer at the scaled
// geometry.
func (e *enhancedRenderer) framebuffer() []byte { return framebufferBytes(e.outputFramebuffer) }

func (e *enhancedRenderer) framebufferStride() int {
	return e.vdp2.FramebufferStride() << e.shift
}

func (e *enhancedRenderer) displayHeight() int {
	return e.vdp2.DisplayHeight() << e.shift
}

// scaleRow derives sub-row k of the row whose record is native at
// the scale shift into dst: the record copied, then every position a
// span or the composite reads carried to the scaled dots. A normal
// scroll screen's row is resolved again with the sub-row, which
// carries its source positions at the shift's more fraction bits
// (ResolveNBGLine). A rotation screen's row steps its parameters to
// the sub-row (scaleRBGRow). The gradation blurs the sub-row with its
// neighbors N sub-dots apart, one native dot. The composite's output
// frame row, width, window runs, and field bootstrap mask scale, and it
// takes the shift; its register-derived fields are the native row's.
// The layer buffer row each span writes and the composite reads is the
// row slot, which placeRow sets on the derived record. It reads the
// rotation state as the row's setup left it, so it runs at the row's
// setup point. The shift is the configuration's.
func (v *VDP2) scaleRow(dst, native *lineRecord, k int32) {
	shift := v.enhance.cfg.shift
	expand := v.enhance.cfg.expandRange
	*dst = *native
	n := int32(1) << shift
	vram := (*compute.VDP2VRAM)(v.vram)
	for i := 0; i < int(native.NSpans); i++ {
		switch entry, layer := spanKind(native.Spans[i]); entry {
		case entryNBGCell, entryNBGBitmap:
			p := &dst.NBG[layer]
			p.Width *= n
			p.SubRow = k
			p.MosaicH *= n
			p.Screen.ScaleShift = shift
			p.Screen.ExpandColor = expand
			screen.ResolveNBGLine(vram, p)
		case entryRBGCell, entryRBGBitmap:
			p := &dst.RBG[layer-screen.LayerRBG0]
			v.scaleRBGRow(p, layer == screen.LayerRBG1, k)
			p.Screen.ExpandColor = expand
		case entryGradation:
			g := &dst.Grad
			g.Width *= n
			g.Step = n
		case entryComposite:
			c := &dst.Comp
			c.Width *= n
			c.ScaleShift = shift
			c.FBRow = c.FBRow*n + k
			if c.FieldBootstrap != 0 {
				c.FieldBootstrap = uint32(n)
			}
			for r := range c.Runs.N {
				c.Runs.Runs[r].X0 *= n
				c.Runs.Runs[r].X1 *= n
			}
			v.scaleSpriteRow(&c.SpriteRow, k)
			c.ExpandSpriteColor = expand
			if expand {
				// The back screen is a decoded 5-bit color.
				c.BackRGB = screen.ExpandColor(c.BackRGB)
			}
		}
	}
}

// scaleSpriteRow carries the composite's VDP1 frame buffer read of a
// native row to sub-row k at the scale shift, in the pair at N times
// each axis. A direct read takes sub-row k of the native row, whose
// byte offset y*width*bytes becomes (N*y+k)*N*width*bytes, and the
// hi-res halving stays, since it halves the scaled column as it does
// the native one. A rotated read keeps its per-column step and starts
// sub-row k at N times the row's start plus k steps of the start's
// per-line advance (dXst, dYst): the frame buffer coordinate and the
// screen coordinate scale together, and the rotation's line counter
// counts display lines, so sub-row k is k over N of one advance. The
// shift is the configuration's.
func (v *VDP2) scaleSpriteRow(r *screen.SpriteRow, k int32) {
	shift := v.enhance.cfg.shift
	switch r.Mode {
	case screen.SpriteRead16:
		r.Row = (r.Row<<shift + uint32(k)*uint32(r.Width)*2) << shift
	case screen.SpriteRead8:
		r.Row = (r.Row<<shift + uint32(k)*uint32(r.Width)) << shift
	case screen.SpriteReadRotated:
		rot := &v.frame.sprRotA
		r.BaseX = r.BaseX<<shift + int64(k)*rot.dxst
		r.BaseY = r.BaseY<<shift + int64(k)*rot.dyst
		r.Shift = shift
	}
	r.Width <<= shift
	r.Height <<= shift
	// Once expanded color has activated, the read's RGB pixels take
	// their 8-bit colors (screen.SpriteWideWord), a direct read's
	// groups from its native row's first pixel: the scaled row the byte
	// offset names, shifted down.
	if v.enhance.wideActive && r.Mode != screen.SpriteReadNone {
		r.Wide = 1
		if r.Mode == screen.SpriteRead16 && r.Width > 0 {
			width := uint32(r.Width) >> shift
			r.GroupRow = screen.EraseGroup(r.Row/(uint32(r.Width)*2)>>shift, 0, width, 2)
		}
	}
}

// scaleOp derives into dst the entry src scaled by the shift: an
// erase's inclusive rectangle becomes its blocks' rectangle, and a normal or
// scaled sprite becomes the scaled sprite over its destination's
// blocks, [N*x0, N*(x1+1)-1] by [N*y0, N*(y1+1)-1] for the inclusive
// destination x0..x1 by y0..y1 (a normal sprite's is its character
// size at its position), with the same flags. A scaled sprite then
// resamples its character at the scaled destination's own midpoints,
// and its rows end where the native rows' records place them
// (ScaledRowEnd). For a normal sprite the midpoint sample reproduces
// the block replication: its column sample (2x+1)*CharW /
// (2*N*CharW) is x >> shift, and its row sample the same, and it
// applies the horizontal flip as the normal sprite does. A sprite's
// entry bounds are its sub-rows and sub-columns, a native row being N
// sub-rows and a native column N sub-columns. A distorted sprite, a
// polygon, a polyline, and a line have their vertices at N times, and
// their entry bounds stay native: generate admits a sub-dot by the
// native line and step whose block holds it. A drawing command's clips cover
// their native dots' blocks, the user clip's exclusive bounds scaled
// so the same strict interior holds the same blocks. The frame
// buffer's geometry scales, and every other field is copied.
func scaleOp(dst, src *draw.DrawOp, shift uint32) {
	n := int32(1) << shift
	*dst = *src
	p := &dst.Pixel
	switch src.Kind {
	case draw.OpErase:
		dst.X[0], dst.Y[0] = n*src.X[0], n*src.Y[0]
		dst.X[2], dst.Y[2] = n*(src.X[2]+1)-1, n*(src.Y[2]+1)-1
	case draw.OpNormalSprite, draw.OpScaledSprite:
		x1, y1 := src.X[2], src.Y[2]
		if src.Kind == draw.OpNormalSprite {
			x1, y1 = src.X[0]+src.CharW-1, src.Y[0]+src.CharH-1
		}
		dst.Kind = draw.OpScaledSprite
		dst.X[0], dst.Y[0] = n*src.X[0], n*src.Y[0]
		dst.X[2], dst.Y[2] = n*(x1+1)-1, n*(y1+1)-1
		dst.LineFrom <<= shift
		dst.LineTo <<= shift
		dst.LineStart <<= shift
		dst.LineEnd <<= shift
	case draw.OpDistortedSprite, draw.OpPolygon, draw.OpPolyline, draw.OpLine:
		for k := range dst.X {
			dst.X[k], dst.Y[k] = n*src.X[k], n*src.Y[k]
		}
	}
	if src.Kind != draw.OpErase {
		p.UCX1, p.UCY1 = n*(p.UCX1+1)-1, n*(p.UCY1+1)-1
		p.UCX2, p.UCY2 = n*p.UCX2, n*p.UCY2
		p.ClipX, p.ClipY = n*(p.ClipX+1)-1, n*(p.ClipY+1)-1
	}
	p.FBWidth *= n
	p.FBHeight *= n
	p.ScaleShift = shift
}

// deriveOp derives into dst the entry src as the renderer draws it:
// scaled (scaleOp), and for a doubled half drawn at every row of the
// doubled Y range. A drawing op under DIE carries Y in the doubled
// range (VDP1 manual Table 1.2), and the walk keeps only the DIL
// parity's rows and halves Y. Clearing DIE makes the same draw keep
// every row at full Y. An erase op has physical rows and no DIE, so
// its rectangle is doubled instead, row r covering doubled rows 2r
// and 2r + 1. FBHeight doubles for both, since it bounds the rows.
// With side set, once mesh transparency has activated, every entry,
// erases included, is drawn with side samples (Side), and a mesh's
// Mesh moves to SideMesh, since its dots of odd mesh parity are drawn
// into the side samples instead of skipped (draw.PixelParams). With
// wide set, for an entry wideOp accepts, the op keeps 8-bit colors
// beside its pixels (Wide).
func deriveOp(dst, src *draw.DrawOp, shift uint32, l fbHalfLayout, side, wide bool) {
	scaleOp(dst, src, shift)
	p := &dst.Pixel
	if side {
		p.Side = 1
		p.SideMesh = p.Mesh
		p.Mesh = 0
	}
	if wide {
		p.Wide = 1
	}
	if !l.doubled {
		return
	}
	if src.Kind == draw.OpErase {
		dst.Y[0] *= 2
		dst.Y[2] = 2*(dst.Y[2]+1) - 1
	} else {
		p.DIE = 0
	}
	p.FBHeight *= 2
}

// scaleRBGRow carries p, a copy of a rotation screen's native row, to
// sub-row k at the scale shift. The width and the horizontal mosaic
// scale, and the rotation parameter window's X ranges scale as window
// edges do. Each parameter the row reads keeps its native row start
// and row coefficient address shifted left, which keeps every block
// corner exact, and advances k times the row's per-line step (VDP2
// manual Sec 6.1: Xst + dXst x Vcnt, KAst + dKAst x Vcnt) at the
// shift's more fraction bits; under double-density interlace a
// field's rows are two display lines apart, so the advance is half
// that. The step is taken from the rotation state as the row's setup
// left it, so sub-row N is the next row's sub-row 0 when that row
// does not re-read. A sub-row past the first reads its line-start
// coefficient at its own row coefficient address, as the native row
// setup reads the row's. The row's vertical count is p's Y, the native
// record's field line, since p is not yet placed at a row slot. rbg1
// selects RBG1, which reads parameter B only. The shift is the
// configuration's.
func (v *VDP2) scaleRBGRow(p *screen.RBGParams, rbg1 bool, k int32) {
	shift := v.enhance.cfg.shift
	fs := &v.frame
	rf, needA, needB := &fs.rbg0F, fs.rbg0F.needA, fs.rbg0F.needB
	if rbg1 {
		rf, needA, needB = &fs.rbg1F, false, true
	}
	vcnt := int64(p.Y)
	n := int32(1) << shift
	p.Width *= n
	p.MosaicH *= n
	p.Screen.ScaleShift = shift
	for i := range p.Window.SX {
		p.Window.SX[i] *= n
		p.Window.EX[i] = n*(p.Window.EX[i]+1) - 1
	}
	var half uint32
	if fs.lsmd3 {
		half = 1
	}
	sets := [2]struct {
		need         bool
		t            *rotParams
		lastX, lastY int64
	}{
		{needA, &rf.paramA, rf.lastVcntXA, rf.lastVcntYA},
		{needB, &rf.paramB, rf.lastVcntXB, rf.lastVcntYB},
	}
	for i, s := range sets {
		if !s.need {
			continue
		}
		rp := &p.Param[i]
		x0, y0 := computePerLine(s.t, vcnt, s.lastX, s.lastY)
		x1, y1 := computePerLine(s.t, vcnt+1, s.lastX, s.lastY)
		rp.Xsp = rp.Xsp<<shift + (int64(k)*(x1-x0))>>half
		rp.Ysp = rp.Ysp<<shift + (int64(k)*(y1-y0))>>half
		rp.Xp <<= shift
		rp.Yp <<= shift
		if rp.CoefEn {
			rp.LineKAst = rp.LineKAst<<shift + (int64(k)*s.t.dkast)>>half
			if k != 0 {
				addr := screen.CoefAddr(rp.LineKAst>>shift, rp.KTAOF, rp.CoefOneWord)
				rp.LineCoef, rp.LineCoefMSB, rp.LineCoefLC = screen.Coefficient((*compute.VDP2VRAM)(v.vram), (*compute.CRAM)(v.cram), addr, rp.CoefOneWord, rp.CoefMode == 3, p.CRKTE)
			}
		}
	}
	screen.PrepareRBGRow(p)
}
