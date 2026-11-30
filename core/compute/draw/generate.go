// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

import "github.com/user-none/erings/core/compute"

// LineKey is the draw order key of line line of the op at ordinal
// seq of its batch: the ordinal above the line, one added so no key
// is zero, which is the order stamp's value where no dot has landed.
// Two dots of one line never share a pixel, so the key needs no
// step. The frame's cycle budget bounds the ordinal under 2^16 (a
// command's table fetch costs 15 cycles), and the drawing coordinate
// range bounds the line under 2^16: VDP1 manual Sec 2.1, Frame
// Buffer Plane, gives -1024 to 1023 on both axes and states that
// operation is not guaranteed beyond it, so a part's edge has at
// most 2047 steps, 2047 << ScaleShift at scale, under 2^16 through
// a scale shift of 5. The walk accepts wider coordinates, and a list
// with an edge of 65536 steps or more, outside the guaranteed range
// by a factor of thirty at native and by 65536 >> ScaleShift native
// steps at scale, would let a line index carry into the ordinal; the
// manual defines no result for such a list. So the key orders the
// batch's lines as the walk drew them.
func LineKey(seq uint32, line int32) uint32 {
	return (seq+1)<<16 | uint32(line)
}

// The round state's regions are the RoundState's three buffers, each
// sized by the host: the order stamps, one per pixel at its finest
// addressing, each the key of the last replace-class dot on the pixel
// or zero; the fragment list heads, one per 16-bit pixel, the slot of
// the pixel's last appended fragment or zero; and the fragment pool,
// its word FragmentCounter the fragment counter in words and its
// fragments from slot FragmentWords, FragmentWords each: the dot's
// key, its pixel and Gouraud value packed, the slot of the next
// fragment of the list or zero, and the color calculation mode. Slot
// 0 holds the counter and is never a fragment, so a zero link ends a
// list. Destination-reading dots never land in an 8-bit frame buffer,
// whose modes replace, so the heads cover the 16-bit pixels.
const (
	FragmentCounter = 0
	FragmentWords   = 4
)

// FragmentCap is the fragments a pool of poolWords words holds: its
// slots after the counter's. The host bounds a round to it.
func FragmentCap(poolWords uint32) uint32 {
	return poolWords/FragmentWords - 1
}

// appendFragment appends a destination-reading dot to its pixel's
// list: a fragment slot reserved from the counter, the dot's words
// stored, and the head exchanged for the slot, the prior head
// becoming the fragment's link. A round is bounded by the host to
// the pool's FragmentCap; a reservation past the end is dropped. A
// wide op's fragment also writes its 8-bit Gouraud value to the
// fragment colors (compute.VDP1WideFragments) at its slot over the
// fragment's words.
func appendFragment(b *Buffers, p *PixelParams, index, key, pixel, gouraud uint32, dv *DotValues) {
	slot := FragmentWords + b.Round.Pool.Add(FragmentCounter, FragmentWords)
	if slot+FragmentWords > uint32(len(b.Round.Pool)) {
		return
	}
	b.Round.Pool[slot] = key
	b.Round.Pool[slot+1] = pixel | gouraud<<16
	b.Round.Pool[slot+3] = p.CC
	if p.Wide != 0 {
		b.WideFragments[slot/FragmentWords] = dv.GouraudWide
	}
	b.Round.Pool[slot+2] = b.Round.Heads.Swap(index, slot)
}

// ClearStamps zeroes order stamp i, once per frame after the op list
// restarts. Entry point: one thread per stamp.
func ClearStamps(rs *compute.RoundState, i uint32) {
	rs.Stamps[i] = 0
}

// ClearLists zeroes fragment list head i and, on the first thread,
// the fragment counter, once per round with destination-reading ops.
// Entry point: one thread per head.
func ClearLists(rs *compute.RoundState, i uint32) {
	rs.Heads[i] = 0
	if i == 0 {
		rs.Pool[FragmentCounter] = 0
	}
}

// Resolve applies the fragment list of 16-bit pixel i, the round's
// destination-reading dots on the pixel, in draw order, over the
// pixel as the write pass left it: the dots keyed above the pixel's
// replace winner, which is the last replace-class dot of the round
// on the pixel or none, each smallest key next, through the mode's
// color calculation against a register read once and stored once. A
// dot keyed below the winner was drawn over by it and is dead, and
// of dots sharing a key one is applied. Entry point: one thread per
// pixel.
//
// The list is in arrival order, not draw order, so each applied
// fragment is found by a walk of the whole list: about F squared over
// two loads for F fragments on the pixel. That is the cheaper form up
// to about sixteen fragments on a pixel, which covers the measured
// workloads, one destination-reading op per frame. Above that a
// bottom-up merge sort of the list in place through the link words,
// about three memory operations per node per pass over log2(F)
// passes, then one apply pass, costs less, more than ten times less
// at a thousand. The cycle budget bounds a round's fragments, so the
// worst case is a slow frame, never a wrong pixel.
func Resolve(fb compute.VDP1FB, rs *compute.RoundState, i uint32) {
	head := rs.Heads[i]
	if head == 0 {
		return
	}
	last := rs.Stamps[i]
	limit := FragmentCap(uint32(len(rs.Pool)))
	dst := uint32(fb.U16BE(i * 2))
	applied := false
	for {
		best := uint32(0xFFFFFFFF)
		bestSlot := uint32(0)
		steps := uint32(0)
		for s := head; s != 0 && steps < limit; s = rs.Pool[s+2] {
			k := rs.Pool[s]
			if k > last && k < best {
				best = k
				bestSlot = s
			}
			steps++
		}
		if bestSlot == 0 {
			break
		}
		v := rs.Pool[bestSlot+1]
		out := ApplyColorCalc(rs.Pool[bestSlot+3], dst, v&0xFFFF, v>>16)
		if out != NoStore {
			dst = out
		}
		applied = true
		last = best
	}
	if applied {
		fb.PutU16BE(i*2, uint16(dst))
	}
}

// PageCopyParams locates a band of staged VDP1 VRAM pages: the slot
// of its first page in the page store and the page table. Slot s of
// the band holds the bytes of page table entry Base+s, and the copy
// writes them to that page of the memory. A frame buffer band also
// carries the scale its frame buffer is held at (ScaleShift, 0
// native), the native frame buffer's width in pixels and pixel size,
// which place a staged byte's pixel in the scaled buffer, and the
// buffer's layout: Doubled is 1 when the buffer holds every row of
// the doubled Y range under double interlace, where native row r is
// doubled rows 2r and 2r + 1, both of which take the byte. Side is 1
// when the buffer holds the side samples in its upper half (mesh
// transparency), which take the byte too.
type PageCopyParams struct {
	Base       uint32
	ScaleShift uint32
	FBWidth    uint32
	Doubled    uint32
	Side       uint32
	Is8bpp     bool
}

// VRAMPages is a submission's staged VDP1 VRAM pages: the page
// store, a whole page per slot in memory order, and the page table,
// the destination page number of each slot.
type VRAMPages struct {
	Store *compute.VDP1PageStore
	Table *compute.PageTable
}

// FBWrites is a submission's staged pages of the bytes the CPU wrote
// into a frame buffer: the page store, the mask store with a bit per
// byte of each slot that the CPU wrote, and the page table.
type FBWrites struct {
	Store *compute.VDP1PageStore
	Masks *compute.MaskStore
	Table *compute.PageTable
}

// CopyVDP1Pages writes word i of a band's staged pages into VDP1
// VRAM. Entry point: one thread per word.
func CopyVDP1Pages(vram *compute.VDP1VRAM, pages *VRAMPages, p *PageCopyParams, i uint32) {
	slot := p.Base + i/compute.PageWords
	word := i % compute.PageWords
	src := slot*compute.PageBytes + word*4
	dst := pages.Table[slot]*compute.PageBytes + word*4
	vram.PutU32BE(dst, pages.Store.U32BE(src))
}

// CopyFBPages writes byte i of a band's staged pages of CPU frame
// buffer writes into the frame buffer where the page's mask marks
// the byte as written. At scale the byte is one lane of a native
// pixel (the address over two in a 16-bit buffer, the address in an
// 8-bit one), and it is written to the same lane of every pixel of
// that pixel's N by N block at the scaled width; into a doubled
// buffer the pixel's rows are 2r and 2r + 1, both written, since a
// CPU write under double interlace is the game's picture for both
// fields. A native buffer at native scale takes the byte at its
// address. With Side set each byte written is written again at the
// same offset in the upper half, so a CPU write leaves a pixel's main
// and side samples equal. Entry point: one thread per byte.
func CopyFBPages(fb compute.VDP1FB, writes *FBWrites, p *PageCopyParams, i uint32) {
	slot := p.Base + i/compute.PageBytes
	b := i % compute.PageBytes
	if writes.Masks[slot*(compute.PageBytes/32)+b/32]&(1<<(b&31)) == 0 {
		return
	}
	addr := writes.Table[slot]*compute.PageBytes + b
	v := writes.Store.U8(slot*compute.PageBytes + b)
	side := uint32(0)
	if p.Side != 0 {
		side = uint32(len(fb)) / 2
	}
	shift := p.ScaleShift
	if shift == 0 && p.Doubled == 0 {
		fb.PutU8(addr, v)
		if side != 0 {
			fb.PutU8(side+addr, v)
		}
		return
	}
	if p.FBWidth == 0 {
		return
	}
	pixel, lane, size := addr>>1, addr&1, uint32(2)
	if p.Is8bpp {
		pixel, lane, size = addr, 0, 1
	}
	width := p.FBWidth << shift
	x := pixel % p.FBWidth << shift
	n := uint32(1) << shift
	for q := range 1 + p.Doubled {
		y := (pixel/p.FBWidth<<p.Doubled + q) << shift
		for dy := range n {
			row := (y + dy) * width
			for dx := range n {
				fb.PutU8((row+x+dx)*size+lane, v)
				if side != 0 {
					fb.PutU8(side+(row+x+dx)*size+lane, v)
				}
			}
		}
	}
}

// GenChunk is the steps of a line one thread of Generate draws as
// one piece: a thread enters a chunk at its first step through the
// closed forms, so a long line is split across threads instead of
// being one thread's dependent chain.
const GenChunk = 32

// OpChunks is the chunks of op's work Generate's threads take apart,
// the most threads that do work for it: an erase's lines, and a drawn
// op's lines by its runs of GenChunk steps. A part of the op outside
// its line range or its bounds takes fewer, so the count holds every
// chunk a thread can be given.
func OpChunks(op *DrawOp) uint32 {
	lines := OpLines(op)
	if lines <= 0 {
		return 0
	}
	if OpForm(op) == OpErase {
		return uint32(lines)
	}
	perLine := (OpDots(op) + GenChunk - 1) / GenChunk
	if perLine <= 0 {
		return 0
	}
	return uint32(lines) * uint32(perLine)
}

// The generate entry points are the device's draw of one entry of a
// batch, a tag and a write entry for each kind of op (GenerateKind)
// and one for an erase. Each is a group entry point with the entry as
// the group's params row, the entry's kind being the one the entry
// point draws, and holds only its kind's walk, so each emitted shader
// holds one form's code. The group's threads take the chunks of the
// entry's lines [LineFrom, LineTo) by stride, the first line from
// LineStart and the last to LineEnd, each entering its line at its
// chunk's first step through the walk's own setup functions and
// running the walk's span over the chunk, with no order between the
// threads. The pass is the entry point dispatched, tag or write, and
// says what the span's pixel write does with a dot, through the pixel
// params of the thread's copy of the entry: the tag pass raises the
// pixel's order stamp to the line's key and the write pass stores the
// dot whose key the stamp holds. A textured line ends where the walk's
// record says the end code rule ended it: a thread entering a line
// part way has not read the end codes before its chunk, and within the
// recorded range a fresh count never ends the line, since the record
// already cut it at the second end code. An entry's last line bounded
// by LineEnd is the same case: the walk had not ended that line when
// the entry closed.
//
// The kinds: a sprite (normal or scaled, at any scale); a
// connecting-line form (distorted sprite or polygon) at native scale,
// and at scale with its lines stepped (squareStepChunk) or flat
// (squareFlatChunk); a segment form (polyline or line) at native scale,
// and at scale stepped or flat; and an erase.
const (
	GenSprite = iota
	GenQuad
	GenQuadScaled
	GenQuadScaledFlat
	GenSegment
	GenSegmentScaled
	GenSegmentScaledFlat
	GenErase
)

// GenerateKind is the kind of op's work, which names the entry points
// that draw it: an erase, a sprite, or a connecting-line or segment
// form, the last two at scale when the op's scale shift is set, where
// they draw by native blocks (quad.go), flat when every dot of a line
// carries one color (squareFlat).
func GenerateKind(op *DrawOp) uint32 {
	switch OpForm(op) {
	case OpErase:
		return GenErase
	case OpNormalSprite, OpScaledSprite:
		return GenSprite
	case OpDistortedSprite, OpPolygon:
		if op.Pixel.ScaleShift == 0 {
			return GenQuad
		}
		if squareFlat(op) {
			return GenQuadScaledFlat
		}
		return GenQuadScaled
	}
	if op.Pixel.ScaleShift == 0 {
		return GenSegment
	}
	if squareFlat(op) {
		return GenSegmentScaledFlat
	}
	return GenSegmentScaled
}

// GenerateSpriteTag is the tag pass of a sprite's draw. At scale a
// sprite row's end comes from its native row's record through
// ScaledRowEnd, and the entry's bounds, scaled, apply to every sub-row
// of the native rows they bound.
func GenerateSpriteTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSprite(b, entry, PassTag, t, n)
}

// GenerateSpriteWrite is the write pass of a sprite's draw.
func GenerateSpriteWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSprite(b, entry, PassWrite, t, n)
}

// GenerateQuadTag is the tag pass of a connecting-line form's draw at
// native scale.
func GenerateQuadTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuad(b, entry, PassTag, t, n)
}

// GenerateQuadWrite is the write pass of a connecting-line form's
// draw at native scale.
func GenerateQuadWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuad(b, entry, PassWrite, t, n)
}

// GenerateQuadScaledTag is the tag pass of a connecting-line form's
// draw at scale with its lines stepped. An entry at scale keeps its
// native bounds, and a sub-dot draws when the native line and step
// whose block holds it (quad.go) lie within them and, on a textured
// line, at or before the native line's record; the same holds for the
// other scaled connecting-line and segment entries.
func GenerateQuadScaledTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuadScaled(b, entry, PassTag, t, n)
}

// GenerateQuadScaledWrite is the write pass of a connecting-line
// form's draw at scale with its lines stepped.
func GenerateQuadScaledWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuadScaled(b, entry, PassWrite, t, n)
}

// GenerateQuadScaledFlatTag is the tag pass of a flat connecting-line
// form's draw at scale.
func GenerateQuadScaledFlatTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuadScaledFlat(b, entry, PassTag, t, n)
}

// GenerateQuadScaledFlatWrite is the write pass of a flat
// connecting-line form's draw at scale.
func GenerateQuadScaledFlatWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateQuadScaledFlat(b, entry, PassWrite, t, n)
}

// GenerateSegmentTag is the tag pass of a segment form's draw at
// native scale.
func GenerateSegmentTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegment(b, entry, PassTag, t, n)
}

// GenerateSegmentWrite is the write pass of a segment form's draw at
// native scale.
func GenerateSegmentWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegment(b, entry, PassWrite, t, n)
}

// GenerateSegmentScaledTag is the tag pass of a segment form's draw
// at scale with its legs stepped.
func GenerateSegmentScaledTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegmentScaled(b, entry, PassTag, t, n)
}

// GenerateSegmentScaledWrite is the write pass of a segment form's
// draw at scale with its legs stepped.
func GenerateSegmentScaledWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegmentScaled(b, entry, PassWrite, t, n)
}

// GenerateSegmentScaledFlatTag is the tag pass of a flat segment
// form's draw at scale.
func GenerateSegmentScaledFlatTag(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegmentScaledFlat(b, entry, PassTag, t, n)
}

// GenerateSegmentScaledFlatWrite is the write pass of a flat segment
// form's draw at scale.
func GenerateSegmentScaledFlatWrite(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateSegmentScaledFlat(b, entry, PassWrite, t, n)
}

// GenerateErase draws an erase, dispatched on its own between the
// rounds of keyed ops it separates: its rows share no pixel, so the
// threads take them by stride and store directly, in no pass.
func GenerateErase(b *Buffers, entry *DrawOp, t, n, g uint32) {
	generateErase(b, entry, t, n)
}

// Generate draws the entry's chunks in the store pass, the pass the
// walk draws in, reading no round state: thread t of n takes its
// chunks by stride, through the body of the entry's kind
// (GenerateKind). Run as thread 0 of 1 it draws the entry's lines and
// steps in order, the walk's own order, so a schedule that draws
// entries one at a time in the list's order needs no rounds.
func Generate(b *Buffers, entry *DrawOp, t, n uint32) {
	switch GenerateKind(entry) {
	case GenErase:
		generateErase(b, entry, t, n)
	case GenSprite:
		generateSprite(b, entry, PassStore, t, n)
	case GenQuad:
		generateQuad(b, entry, PassStore, t, n)
	case GenQuadScaled:
		generateQuadScaled(b, entry, PassStore, t, n)
	case GenQuadScaledFlat:
		generateQuadScaledFlat(b, entry, PassStore, t, n)
	case GenSegment:
		generateSegment(b, entry, PassStore, t, n)
	case GenSegmentScaled:
		generateSegmentScaled(b, entry, PassStore, t, n)
	case GenSegmentScaledFlat:
		generateSegmentScaledFlat(b, entry, PassStore, t, n)
	}
}

// entryLineEnd is the end the entry sets on its line boundLine, in
// the bounds' units: LineEnd on the entry's last line when it is set,
// an end the walk had not reached when the entry closed, and -1
// otherwise, where the line's own record ends it.
func entryLineEnd(op *DrawOp, boundLine, lastLine int32) int32 {
	if boundLine == lastLine && op.LineEnd != 0 {
		return int32(op.LineEnd)
	}
	return -1
}

// genEntry is a thread's copy of an entry being drawn, with the pass
// and the route its dots take (pixelRoute), and the chunks it splits
// into: the entry's lines, the chunks per line, and the bounds. A
// sprite's bounds are scaled with it, and at scale a sprite row is a
// sub-row of native row row >> ScaleShift. A connecting line's or a
// segment's at scale stay native (genBlocks), counting whole blocks
// (native dots): the lines drawn are the native lines' sub-lines, line
// l in the block of native line l >> ScaleShift, while a segment
// form's lines are its legs, which do not multiply. FirstLine and
// LastLine are the entry's first and last lines in the bounds' units,
// and the chunks [0, Total) run over lines [LineFrom, LineTo).
type genEntry struct {
	Op         DrawOp
	Form       uint32
	Lines      int32
	PerLine    int32
	BoundLines int32
	BoundShift uint32
	LineShift  uint32
	FirstLine  int32
	LastLine   int32
	LineFrom   uint32
	LineTo     uint32
	Total      uint32
}

// genChunk is chunk c of an entry: its line and first step, the line's
// draw order key, the line's native line in the bounds' units, and the
// entry's bounds on that line, its start step and its end (entryLineEnd).
type genChunk struct {
	Line      int32
	J0        int32
	Key       uint32
	BoundLine int32
	Start     int32
	End       int32
}

// genBlocks is the entry at native scale, which a connecting-line or
// segment form at scale is bounded and drawn by.
type genBlocks struct {
	Native DrawOp
}

// beginGenerate sets e up as the entry drawn in the pass, its bounds
// its own, and reports whether it holds a chunk (genSetup, genBounds).
func beginGenerate(e *genEntry, entry *DrawOp, pass uint32) bool {
	if !genSetup(e, entry, pass) {
		return false
	}
	return genBounds(e)
}

// beginGenerateBlocks sets e up as the entry drawn in the pass by
// native blocks, the scaled connecting-line and segment kinds, with bk
// the entry at native scale, and reports whether it holds a chunk. The
// bounds count native lines and steps, and a connecting-line form's
// lines are the native lines' sub-lines.
func beginGenerateBlocks(e *genEntry, bk *genBlocks, entry *DrawOp, pass uint32) bool {
	if !genSetup(e, entry, pass) {
		return false
	}
	bk.Native = nativeOp(&e.Op)
	e.BoundShift = 0
	if e.Form == OpDistortedSprite || e.Form == OpPolygon {
		e.BoundLines = OpLines(&bk.Native)
		e.LineShift = e.Op.Pixel.ScaleShift
	}
	return genBounds(e)
}

// genSetup copies the entry into e for the pass, with its lines, form,
// and chunks per line, its bounds its own lines, and reports whether
// it can hold a chunk. An op whose dots cannot land, wholly outside
// the system clip, holds none: at scale a part off the screen by a
// margin can still hold millions of sub-dots.
func genSetup(e *genEntry, entry *DrawOp, pass uint32) bool {
	e.Op = *entry
	e.Op.Pixel.Pass = pass
	e.Op.Pixel.Route = pixelRoute(&e.Op.Pixel)
	e.Lines = OpLines(&e.Op)
	if e.Lines == 0 {
		return false
	}
	if _, _, _, _, ok := OpBox(&e.Op); !ok {
		return false
	}
	e.Form = OpForm(&e.Op)
	e.PerLine = (OpDots(&e.Op) + GenChunk - 1) / GenChunk
	if e.PerLine <= 0 {
		return false
	}
	e.BoundLines = e.Lines
	e.BoundShift, e.LineShift = e.Op.Pixel.ScaleShift, 0
	return true
}

// genBounds sets e's lines and chunks from its bounds, LineFrom and
// LineTo in the bounds' units, and reports whether it holds a chunk.
func genBounds(e *genEntry) bool {
	from := e.Op.LineFrom
	to := e.Op.LineTo
	if to == 0 || to > uint32(e.BoundLines) {
		to = uint32(e.BoundLines)
	}
	if from >= to {
		return false
	}
	e.FirstLine = int32(from) >> e.BoundShift
	e.LastLine = (int32(to) - 1) >> e.BoundShift
	e.LineFrom = from << e.LineShift
	e.LineTo = min(to<<e.LineShift, uint32(e.Lines))
	e.Total = (e.LineTo - e.LineFrom) * uint32(e.PerLine)
	return true
}

// chunkAt sets ch to chunk c of the entry. The line's native line in
// the bounds' units is the line itself, a sprite sub-row's native row,
// or the native line whose block holds a connecting sub-line. The
// first line starts at LineStart, and the last ends at LineEnd when
// set (entryLineEnd), so that line's record is not final and is not
// read.
func chunkAt(e *genEntry, c uint32, ch *genChunk) {
	ch.Line = int32(e.LineFrom + c/uint32(e.PerLine))
	ch.J0 = int32(c%uint32(e.PerLine)) * GenChunk
	ch.Key = LineKey(e.Op.Seq, ch.Line)
	ch.BoundLine = ch.Line >> e.BoundShift
	if e.LineShift != 0 {
		ch.BoundLine = min(ch.Line>>e.LineShift, e.BoundLines-1)
	}
	ch.Start = 0
	if ch.BoundLine == e.FirstLine {
		ch.Start = int32(e.Op.LineStart)
	}
	ch.End = entryLineEnd(&e.Op, ch.BoundLine, e.LastLine)
}

// generateErase is the body of an erase's draw: thread t of n stores
// the entry's rows by stride.
func generateErase(b *Buffers, entry *DrawOp, t, n uint32) {
	op := *entry
	lines := OpLines(&op)
	if lines == 0 {
		return
	}
	if _, _, _, _, ok := OpBox(&op); !ok {
		return
	}
	for r := int32(t); r < lines; r += int32(n) {
		EraseRows(b.FB, &op, r, r+1)
	}
}

// generateSprite is the body of a sprite's draw in the pass: thread t
// of n draws its chunks of the entry's rows.
func generateSprite(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	if !beginGenerate(&e, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var st SpriteRow
		BeginSpriteRow(&e.Op, &st, ch.Line)
		if ch.End >= 0 {
			st.End = min(ch.End, st.End)
		} else {
			st.End = min(RecordedLineEnd(b.Records, &e.Op, ch.Line), st.End)
		}
		st.Key = ch.Key
		st.X = max(ch.J0, ch.Start)
		x1 := min(ch.J0+GenChunk, st.End)
		if st.X < x1 {
			SpriteRowSpan(b, &e.Op, &st, ch.Line, x1, UnboundedCycles, 1)
		}
	}
}

// generateQuad is the body of a connecting-line form's draw at native
// scale in the pass: thread t of n draws its chunks of the entry's
// connecting lines.
func generateQuad(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	if !beginGenerate(&e, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var st QuadLine
		BeginQuadLine(&e.Op, &st, ch.Line)
		if ch.End >= 0 {
			st.JEnd = min(ch.End-1, st.JEnd)
		} else if RecordStride(&e.Op) != 0 {
			st.JEnd = min(RecordedLineEnd(b.Records, &e.Op, ch.Line)-1, st.JEnd)
		}
		st.Key = ch.Key
		st.J = max(st.J, ch.J0, ch.Start)
		j1 := min(ch.J0+GenChunk, st.JEnd+1)
		if st.J < j1 {
			QuadLineSpan(b, &e.Op, &st, j1, UnboundedCycles, 1)
		}
	}
}

// generateSegment is the body of a segment form's draw at native
// scale in the pass: thread t of n draws its chunks of the entry's
// legs.
func generateSegment(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	if !beginGenerate(&e, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var st Segment
		x1, y1, x2, y2, gStart, gEnd := e.Op.X[0], e.Op.Y[0], e.Op.X[1], e.Op.Y[1], e.Op.Gouraud[0], e.Op.Gouraud[1]
		if e.Op.Kind == OpPolyline {
			x1, y1, x2, y2, gStart, gEnd = PolylineLeg(&e.Op, ch.Line)
		}
		BeginSegment(&st, x1, y1, x2, y2, gStart, gEnd)
		st.Key = ch.Key
		st.I = max(ch.J0, ch.Start)
		i1 := min(ch.J0+GenChunk, st.IMax+1)
		if ch.End >= 0 {
			i1 = min(i1, ch.End)
		}
		if st.I < i1 {
			SegmentSpan(b, &e.Op, &st, i1, UnboundedCycles, 1)
		}
	}
}

// quadScaledLine sets l up as the sub-line of chunk ch of a
// connecting-line form drawn at scale, bk the entry at native scale,
// and next as the line after it, each bounded as the entry bounds it
// when the entry holds it, and reports whether l leaves next the
// sub-dots next claims. A line past the entry whose record is pending
// has no known extent, so the line before it keeps the sub-dots it may
// claim, and the entry drawn next writes them a second time.
func quadScaledLine(b *Buffers, e *genEntry, bk *genBlocks, ch *genChunk, l *squareLine, next *squareGeom) bool {
	squareQuadLine(b, l, &e.Op, &bk.Native, e.Form, ch.Line, ch.BoundLine, ch.Start, ch.End)
	if ch.Line+1 >= e.Lines {
		return false
	}
	nl := min((ch.Line+1)>>e.LineShift, e.BoundLines-1)
	squareNextQuad(b, next, &e.Op, &bk.Native, e.Form, ch.Line+1, nl, entryLineEnd(&e.Op, nl, e.LastLine))
	return next.AxisX == l.G.AxisX && (!next.Pending || uint32(ch.Line+1) < e.LineTo)
}

// generateQuadScaled is the body of a connecting-line form's draw at
// scale with its lines stepped in the pass: thread t of n draws its
// chunks of the entry's sub-lines by native blocks.
func generateQuadScaled(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	var bk genBlocks
	if !beginGenerateBlocks(&e, &bk, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var l squareLine
		var next squareGeom
		cut := quadScaledLine(b, &e, &bk, &ch, &l, &next)
		squareStepChunk(b, &e.Op, &l, ch.Key, ch.J0, cut, &next)
	}
}

// generateQuadScaledFlat is the body of a flat connecting-line form's
// draw at scale in the pass: thread t of n draws its chunks of the
// entry's sub-lines by native blocks.
func generateQuadScaledFlat(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	var bk genBlocks
	if !beginGenerateBlocks(&e, &bk, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var l squareLine
		var next squareGeom
		cut := quadScaledLine(b, &e, &bk, &ch, &l, &next)
		squareFlatChunk(b, &e.Op, &l, ch.Key, ch.J0, cut, &next)
	}
}

// generateSegmentScaled is the body of a segment form's draw at scale
// with its legs stepped in the pass: thread t of n draws its chunks of
// the entry's legs by native blocks.
func generateSegmentScaled(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	var bk genBlocks
	if !beginGenerateBlocks(&e, &bk, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var l squareLine
		var next squareGeom
		squareSegment(&l, &e.Op, &bk.Native, e.Form, ch.Line, ch.Start, ch.End)
		squareStepChunk(b, &e.Op, &l, ch.Key, ch.J0, false, &next)
	}
}

// generateSegmentScaledFlat is the body of a flat segment form's draw
// at scale in the pass: thread t of n draws its chunks of the entry's
// legs by native blocks.
func generateSegmentScaledFlat(b *Buffers, entry *DrawOp, pass, t, n uint32) {
	var e genEntry
	var bk genBlocks
	if !beginGenerateBlocks(&e, &bk, entry, pass) {
		return
	}
	for c := t; c < e.Total; c += n {
		var ch genChunk
		chunkAt(&e, c, &ch)
		var l squareLine
		var next squareGeom
		squareSegment(&l, &e.Op, &bk.Native, e.Form, ch.Line, ch.Start, ch.End)
		squareFlatChunk(b, &e.Op, &l, ch.Key, ch.J0, false, &next)
	}
}
