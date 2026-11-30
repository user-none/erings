// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
	"github.com/user-none/erings/internal/hostgpu"
)

// The VDP1 on the device.
//
// The walk charges every op's cycles and stores its line records
// without drawing it (draw.DrawState.Timing), and the device draws
// the ops into its own pair from the VDP1's list; the walk draws
// into the CPU pair only after a CPU read of the frame buffer has
// asked for it (syncPair). After the VDP1's tick of every line the renderer
// takes the entries appended since its last take and the VRAM pages
// written since, into the region being filled, as one line record:
// the pages before the entries, since the tick read the memory after
// the line's writes landed. Every entry is complete at the take: the
// VDP1 closes the entry of the command in progress at the end of the
// tick, so an op the walk is inside spans entries, one per line,
// and the events the list takes between ticks land between them. The
// records of a region are encoded into its batch ahead of the VDP2
// rows.
//
// A batch's ops are drawn in rounds. A round is a run of ops drawn
// into one frame buffer by the two passes of the draw package's
// generate entries, a tag and a write entry for each kind of op
// (draw.GenerateKind): every op's dots tag their pixels with the op's
// line keys, and every op's dots are drawn again where the tag is
// theirs, so a pixel takes the round's last dot, which is the walk's
// order. The threads of a dispatch draw the round's ops of one class
// (opClass), one kind of one size, so each dispatch runs the shader of
// its kind alone and a small sprite is not given the threads a
// full-screen part needs. The stamps order the round's ops whatever
// dispatch draws them, so a pass's dispatches need no order between
// them. A round ends
// where the order between ops is not in the stamps: at an erase, which
// is dispatched alone between its rounds; at a change of the frame
// buffer drawn into; and at a page band that holds a page an op of
// the round reads, since an op reads VRAM as of its own line, so the
// ops before the band draw before its copy and the ops after it draw
// after. A band no pending op reads copies at once, ahead of the
// round, which reads none of it.
//
// The order stamps are one buffer for every round and are cleared
// once per frame, after the op list restarts. An op's ordinal grows
// over the frame's list, so a stamp left by an earlier round is below
// every key of a later one: the tag pass raises it as if it were
// clear, and the write pass, which stores only where the stamp holds
// one of its own ops' keys, never takes it for a dot. The same holds
// for a stamp cleared between rounds, so the stamps can be replaced
// and cleared anywhere in the list: they hold one stamp per pixel of
// the frame buffer mode with the most pixels an op has drawn in, and
// grow when an op draws in a mode with more (grow).
//
// The bytes the CPU writes into a frame buffer reach the device pair
// on their own: the VDP1 shadows them with a per-byte mask, and a
// take carries the marked pages, applied under their masks ahead of
// the line's ops and behind the rounds before, since the walk landed
// them before the line's tick. A page copy of the CPU pair would
// carry the ops' own dots with it and blend the destination-reading
// ones twice.
//
// The composite binds the display half of the device pair
// (captureSprite). A CPU read of the frame buffer brings the CPU
// pair up to date from the device pair first (VDP1.waitPair,
// syncPair) and the walk keeps it from then on.
//
// The enhanced renderer's core (renderer_enhanced_gpu.go) draws the
// same takes into a pair at N times each axis while the walk keeps
// the CPU pair: each entry scaled (scaleOp), a destination-reading
// entry split on its native lines before it is scaled, and each CPU
// write's byte copied to its block.

// gpuVDP1LargeDots is the dots (lines by dots) above which an op is
// large. The size classes keep ops of like size in one dispatch, so
// the threads the device gives a dispatch's ops (GroupThreads) fit
// all of them.
const gpuVDP1LargeDots = 4096

// The op classes (opClass): each drawing kind of draw.GenerateKind in
// a small and a large class, class 2*kind + size, then the erase,
// which is dispatched alone and takes no size. gpuOpClasses is the
// count, the op arrays a region holds.
const (
	gpuEraseClass = 2 * draw.GenErase
	gpuOpClasses  = gpuEraseClass + 1
)

// gpuOpArrayStart is the ops a class's array is first allocated with:
// at open for the classes the renderer draws (drawsClass), at its first
// op in a region for any other. It doubles when full.
const gpuOpArrayStart = 1024

// gpuGenerateEntries is the tag and the write entry of each drawing
// kind, by draw.GenerateKind.
var gpuGenerateEntries = [draw.GenErase][2]int{
	draw.GenSprite:            {entryGenerateSpriteTag, entryGenerateSpriteWrite},
	draw.GenQuad:              {entryGenerateQuadTag, entryGenerateQuadWrite},
	draw.GenQuadScaled:        {entryGenerateQuadScaledTag, entryGenerateQuadScaledWrite},
	draw.GenQuadScaledFlat:    {entryGenerateQuadScaledFlatTag, entryGenerateQuadScaledFlatWrite},
	draw.GenSegment:           {entryGenerateSegmentTag, entryGenerateSegmentWrite},
	draw.GenSegmentScaled:     {entryGenerateSegmentScaledTag, entryGenerateSegmentScaledWrite},
	draw.GenSegmentScaledFlat: {entryGenerateSegmentScaledFlatTag, entryGenerateSegmentScaledFlatWrite},
}

// gpuStoreVDP1Pages is the slots of a region's VDP1 page store. A
// region takes a line's pages only while it can still hold a whole
// memory, so a take never overflows: a region that cannot is
// submitted first.
const gpuStoreVDP1Pages = compute.VDP1PageStoreBytes / compute.PageBytes

// gpuVDP1Records is the line records a region starts with: a record
// per line of the frame, with room for the splits at erases and
// buffer changes. The page copy params rows are gpuVDP1CopyKinds per
// record, the VRAM band and the frame buffer band of each half. Both
// grow when a frame's lines exceed them.
const (
	gpuVDP1Records   = 2 * rowRecordMax
	gpuVDP1CopyKinds = 3
)

// gpuOpSize is the bytes of an op in the device arrays, the Go
// struct's size, which the compile stage holds the device to.
const gpuOpSize = unsafe.Sizeof(draw.DrawOp{})

// gpuVDP1Line is one line record of a region: the VDP1 page slots
// taken at it, the op slots of each class taken at it, the physical
// frame buffer those ops draw into, and, for the record an erase op
// is, the erase's slot in the erase array (-1 otherwise).
// The pages and the chunks of its ops are gathered as the ops are put,
// so the encode never reads the op arrays, which the CPU writes and
// the device reads.
type gpuVDP1Line struct {
	vram   [2]int
	fb     [2][2]int // the slots of the CPU frame buffer writes taken at the line, by physical buffer
	ops    [gpuOpClasses][2]int
	erase  int
	buffer uint32
	frags  uint32 // the fragments the record's destination-reading ops can append, at most the capacity
	// fbCopy is the params of the record's copies of CPU frame buffer
	// writes into each half but the base: the scale shift, the frame
	// buffer's native width and pixel size as the take found them,
	// and the half's layout (VDP2.pageCopyParams).
	fbCopy [2]draw.PageCopyParams
	band   gpuPageSet              // the VDP1 pages of the VRAM band taken at the line
	pages  gpuPageSet              // the pages the record's ops read (addOpPages)
	chunks [gpuOpClasses]gpuChunks // by class, the chunks of the record's ops
	// side is set when the record's ops are drawn with side samples
	// (mesh transparency), which every op taken after the activation is
	// and none before, and meshStamps when one of them is a mesh
	// replace-class op, which raises the mesh stamps. resolve is the
	// frame buffer geometry of the record's ops, which its round's
	// resolve reads.
	side, meshStamps bool
	resolve          draw.SideResolveParams
	// wide is set when one of the record's ops is wide (expanded
	// color), which every color calculation op taken after the
	// activation is and none before, and wideResolve is the frame
	// buffer geometry of its first wide op, which a round of wide ops
	// without side samples resolves by (draw.WideResolveParams).
	wide        bool
	wideResolve draw.WideResolveParams
	// counts is the erase groups an erase record covers, with the
	// groups' count countGroups, which the encode advances after the
	// erase (expanded color, wideEraseParams); 0 groups for any other
	// record and before expanded color has activated.
	counts      draw.EraseCountParams
	countGroups int
}

// gpuChunks is the chunks of a set of ops (draw.OpChunks): the largest
// op's and every op's together, each held under 2^31.
type gpuChunks struct {
	most, sum int
}

// add counts an op of n chunks.
func (c *gpuChunks) add(n uint32) {
	m := int(min(n, math.MaxInt32))
	c.most = max(c.most, m)
	c.sum = min(c.sum+m, math.MaxInt32)
}

// union counts every op o counts.
func (c *gpuChunks) union(o gpuChunks) {
	c.most = max(c.most, o.most)
	c.sum = min(c.sum+o.sum, math.MaxInt32)
}

// hasOps reports whether the record holds ops of any class.
func (r *gpuVDP1Line) hasOps() bool {
	for _, o := range r.ops {
		if o[1] > o[0] {
			return true
		}
	}
	return false
}

// addOp gathers into the record the pages and the chunks of op, put in
// the class's array, whether it is drawn with side samples and raises
// the mesh stamps, and for the record's first such op the frame buffer
// geometry its resolve reads (draw.SideResolveParams), and whether it
// is wide, with the geometry of the record's first wide op
// (draw.WideResolveParams).
func (r *gpuVDP1Line) addOp(op *draw.DrawOp, class int) {
	r.pages.addOpPages(op)
	r.chunks[class].add(draw.OpChunks(op))
	p := &op.Pixel
	if p.Side != 0 && !r.side {
		r.side = true
		r.resolve = draw.SideResolveParams{FBWidth: p.FBWidth, ScaleShift: p.ScaleShift, DIE: p.DIE, DILOdd: p.DILOdd}
	}
	if p.Wide != 0 && !r.wide {
		r.wide = true
		r.wideResolve = draw.WideResolveParams{FBWidth: p.FBWidth, ScaleShift: p.ScaleShift}
	}
	r.meshStamps = r.meshStamps || p.SideMesh != 0 && !draw.ReadsDestination(p)
}

// gpuPageSet is a set of VDP1 VRAM pages.
type gpuPageSet [vdp1VRAMPages / 64]uint64

func (s *gpuPageSet) add(page uint32) { s[page>>6] |= 1 << (page & 63) }

// union adds every page of o.
func (s *gpuPageSet) union(o *gpuPageSet) {
	for i := range s {
		s[i] |= o[i]
	}
}

// intersects reports whether a page is in both s and o.
func (s *gpuPageSet) intersects(o *gpuPageSet) bool {
	for i := range s {
		if s[i]&o[i] != 0 {
			return true
		}
	}
	return false
}

// addRange adds the pages of the byte range [addr, addr+size) of
// VDP1 VRAM, wrapped to the memory: from the page of the first byte
// to the page of the last, every page when the range covers the
// memory.
func (s *gpuPageSet) addRange(addr, size uint32) {
	if size == 0 {
		return
	}
	if size >= vdp1VRAMSize {
		for i := range s {
			s[i] = ^uint64(0)
		}
		return
	}
	first := (addr & (vdp1VRAMSize - 1)) / compute.PageBytes
	last := ((addr + size - 1) & (vdp1VRAMSize - 1)) / compute.PageBytes
	for p := first; ; p = (p + 1) & (vdp1VRAMPages - 1) {
		s.add(p)
		if p == last {
			return
		}
	}
}

// addOpPages adds the pages an op reads: its character data and its
// color lookup table (draw.OpCharData, draw.OpColorTable).
func (s *gpuPageSet) addOpPages(op *draw.DrawOp) {
	s.addRange(draw.OpCharData(op))
	s.addRange(draw.OpColorTable(op))
}

// opClass is the class whose array op goes in: the erase class for an
// erase, otherwise its kind's (draw.GenerateKind) large class above
// gpuVDP1LargeDots dots by lines and its small class at or below.
func opClass(op *draw.DrawOp) int {
	kind := int(draw.GenerateKind(op))
	if kind == draw.GenErase {
		return gpuEraseClass
	}
	if int64(draw.OpLines(op))*int64(draw.OpDots(op)) > gpuVDP1LargeDots {
		return 2*kind + 1
	}
	return 2 * kind
}

// gpuVDP1Round is the round being gathered by the encode: its op
// slot ranges by class, the frame buffer it draws into, the pages
// its ops read, the fragments its ops can append, and by class the
// chunks of its ops.
type gpuVDP1Round struct {
	open   bool
	ops    [gpuOpClasses][2]int
	buffer uint32
	pages  gpuPageSet
	frags  uint32
	chunks [gpuOpClasses]gpuChunks
	// side, meshStamps, and resolve are the records' (gpuVDP1Line): a
	// round holds records of one side, which selects its resolve, and
	// takes the geometry of its first record, whose index first is the
	// round's side and wide resolve params row. wide is set when a
	// record of the round is wide, with the geometry of the first such
	// record: the round's fragments are then all wide ops', since every
	// color calculation op is wide from the activation on and the
	// activation submits the records taken before it, so the round
	// resolves through the wide forms.
	side, meshStamps bool
	resolve          draw.SideResolveParams
	first            int
	wide             bool
	wideResolve      draw.WideResolveParams
}

// growOps gives region s an op array for class with twice the slots it
// had, gpuOpArrayStart for the class's first, keeping the ops put and
// releasing the old array. The region is idle: its buffers are grown
// as it is filled, after the wait on the submission that last read
// it.
func (g *gpuRenderer) growOps(s *gpuStaging, class int) error {
	ops := max(2*s.opCap[class], gpuOpArrayStart)
	b, err := g.prog.Device.NewBuffer(ops*int(gpuOpSize), hostgpu.BufferUpload)
	if err != nil {
		return err
	}
	if old := s.ops[class]; old != nil {
		copy(b.Bytes(), old.Bytes())
		g.releaseBuffer(old)
	}
	s.ops[class] = b
	s.opCap[class] = ops
	g.all = append(g.all, b)
	return nil
}

// drawsClass reports whether the renderer's ops fall in class, whose
// arrays it allocates when it opens so a frame does not: the erase and
// sprite classes, and the connecting-line and segment classes of the
// renderer's scale, the scaled kinds when its ops are scaled
// (draw.GenerateKind).
func (g *gpuRenderer) drawsClass(class int) bool {
	switch class / 2 {
	case draw.GenQuad, draw.GenSegment:
		return g.shift == 0
	case draw.GenQuadScaled, draw.GenQuadScaledFlat, draw.GenSegmentScaled, draw.GenSegmentScaledFlat:
		return g.shift != 0
	}
	return true
}

// growRecords gives region s a line record buffer of at least recWords
// words, releasing the one it had. The region is idle: its buffers are
// grown as it is filled or submitted, after the wait on the submission
// that last read it.
func (g *gpuRenderer) growRecords(s *gpuStaging, recWords int) error {
	if recWords > s.recWords {
		b, err := g.prog.Device.NewBuffer(recWords*4, hostgpu.BufferUpload)
		if err != nil {
			return err
		}
		if s.rec != nil {
			g.releaseBuffer(s.rec)
		}
		s.rec = b
		s.recWords = recWords
		g.all = append(g.all, b)
	}
	return nil
}

// releaseBuffer releases a buffer the renderer replaced and drops it
// from the list close releases.
func (g *gpuRenderer) releaseBuffer(b hostgpu.Buffer) {
	for i, held := range g.all {
		if held == b {
			g.all = append(g.all[:i], g.all[i+1:]...)
			break
		}
	}
	b.Release()
}

// vdp1Line runs after the VDP1's tick of a line: it takes the VRAM
// pages written since the last take and the ops completed since the
// last take into the region being filled, as the line's records. A
// region that cannot hold a whole memory of pages is submitted first.
func (g *gpuRenderer) vdp1Line(int) {
	g.takeVDP1(false)
}

// takeVDP1 is the take of vdp1Line: the VRAM pages and CPU frame
// buffer writes since the last take, then the entries the shared take
// yields (opTake), staged into the region as the line's records. The
// batch's line records are copied when it is submitted, so the take's
// wait for final records holds for the device as it does for the
// software renderer. At the end of the display, before the list
// restarts, every entry is taken as it stands.
func (g *gpuRenderer) takeVDP1(all bool) {
	v, v2 := g.vdp1, g.vdp2
	s := &g.staging[g.cur]
	if s.vdp1Slots+vdp1VRAMPages > gpuStoreVDP1Pages || s.fbSlots+2*vdp1FBPages > gpuStoreVDP1Pages {
		g.submitBatch()
		s = &g.staging[g.cur]
	}
	take := v2.beginOps(v, g.enhanced, all)
	if take.end > v.opsTaken && len(v.lineRecords) > s.recWords {
		if err := g.growRecords(s, len(v.lineRecords)); err != nil {
			g.failure = err
			return
		}
	}
	rec := g.newVDP1Line(s)
	g.pages = v.vramDirty.take(g.pages[:0])
	for _, p := range g.pages {
		s.vdp1Pages[s.vdp1Slots] = p
		copy(s.vdp1Bytes[s.vdp1Slots*compute.PageBytes:], v.vram[p*compute.PageBytes:(p+1)*compute.PageBytes])
		s.vdp1Slots++
		rec.band.add(p)
	}
	rec.vram[1] = s.vdp1Slots
	for h := range rec.fb {
		rec.fb[h][0] = s.fbSlots
		s.fbSlots, g.pages = v.takeFBPages(uint32(h), s.fbSlots, s.fbPages, s.fbMaskWords, s.fbBytes, g.pages)
		rec.fb[h][1] = s.fbSlots
	}
	var scaled draw.DrawOp
	for op, ok := take.next(&scaled); ok; op, ok = take.next(&scaled) {
		if take.activations != 0 {
			// The line's pages and the entries before this one go in
			// the submission ahead of the activation, against the
			// buffers they were taken for.
			a := take.activations
			take.activations = 0
			g.pushVDP1Line(s, &rec)
			if a&activationMesh != 0 {
				if err := g.activateMesh(); err != nil {
					g.failure = err
					return
				}
			}
			if a&activationWide != 0 {
				if err := g.activateWide(); err != nil {
					g.failure = err
					return
				}
			}
			s = &g.staging[g.cur]
			rec = g.newVDP1Line(s)
		}
		// A frame buffer holds at most one pixel per byte, which bounds
		// the op's pixels whatever its params hold.
		if px := min(int(op.Pixel.FBWidth)*int(op.Pixel.FBHeight), compute.VDP1FBSize); px > g.fbPixels {
			g.fbPixels = px
			if err := g.grow(); err != nil {
				g.failure = err
				return
			}
		}
		// The enhanced renderer draws the entry as the take derived
		// it for its pair (deriveOp); the line records stay the native
		// op's.
		dev := op
		if g.enhanced {
			dev = &scaled
		}
		class := opClass(dev)
		if op.Kind == draw.OpErase {
			g.pushVDP1Line(s, &rec)
			slot := g.putOp(s, dev, class)
			erase := gpuVDP1Line{erase: slot, buffer: op.Buffer}
			erase.chunks[class].add(draw.OpChunks(dev))
			if g.wide() {
				erase.counts, erase.countGroups = wideEraseParams(dev)
			}
			s.lines = append(s.lines, erase)
			rec = g.newVDP1Line(s)
			continue
		}
		if rec.hasOps() && rec.buffer != op.Buffer {
			g.pushVDP1Line(s, &rec)
			rec = g.newVDP1Line(s)
		}
		rec.buffer = op.Buffer
		if n := draw.OpRecordWords(op); n > 0 {
			s.recLo = min(s.recLo, op.RecordBase)
			s.recHi = max(s.recHi, op.RecordBase+n)
		}
		if !draw.ReadsDestination(&op.Pixel) {
			g.putOp(s, dev, class)
			rec.ops[class][1] = s.opSlots[class]
			rec.addOp(dev, class)
			continue
		}
		g.putPieces(s, &rec, op, dev, class)
	}
	g.pushVDP1Line(s, &rec)
}

// activateMesh doubles the pair and the stamps at mesh transparency's
// activation, before the activating entry is put, without waiting on
// the device. The region being filled is submitted first, so every
// record taken so far draws into the pair it was taken for. The
// doubled halves replace the pair, and the next submission copies each
// old half into both halves of its replacement ahead of everything
// else (submitBatch), so every pixel's main and side samples start
// equal and the composite's bound half carries over (spriteBind). The
// doubled stamps replace the stamps and are cleared before the next
// round (stampsStale): every key drawn later in the frame is above
// every key drawn earlier, so cleared stamps order the rest of the
// frame as the old ones would. The old buffers are retired to the
// region whose submission holds the copy, the last to bind them, and
// released after the wait on it (advanceStaging). Expanded color's
// planes, once allocated, are doubled and copied the same way.
func (g *gpuRenderer) activateMesh() error {
	g.submitBatch()
	if g.failure != nil {
		return g.failure
	}
	v := g.vdp2
	sz := bufferSizes(g.shift, gpuStagingRegions*g.batchRows*g.maxRowSlots, v.frame.width, v.DisplayHeight(), g.fbPixels, v.rowFactor(), v.sampleFactor(), g.wide())
	var pair [2]hostgpu.Buffer
	for h := range pair {
		b, err := g.prog.Device.NewBuffer(sz.pairBytes, hostgpu.BufferWorking)
		if err != nil {
			return err
		}
		g.all = append(g.all, b)
		pair[h] = b
	}
	stamps, err := g.prog.Device.NewBuffer(sz.stamps*4, hostgpu.BufferWorking)
	if err != nil {
		return err
	}
	g.all = append(g.all, stamps)
	s := &g.staging[g.cur]
	s.retired = append(s.retired, g.vdp1FB[0], g.vdp1FB[1], g.stamps)
	for h := range pair {
		if g.spriteBind == g.vdp1FB[h] {
			g.spriteBind = pair[h]
		}
	}
	g.pairFrom = g.vdp1FB
	g.vdp1FB = pair
	g.stamps = stamps
	g.stampsStale = true
	g.stampsDoubled = true
	g.meshStampsClean = false
	// Expanded color's planes, once allocated, double with the pair by
	// the same rule (wideFrom), and the erase counts, which the samples
	// share, are kept.
	if g.wideColors[0] != nil {
		for h := range g.wideColors {
			planes := [2]*hostgpu.Buffer{&g.wideColors[h], &g.wideTags[h]}
			for k, plane := range planes {
				b, err := g.prog.Device.NewBuffer(sz.wideColorBytes, hostgpu.BufferWorking)
				if err != nil {
					return err
				}
				g.all = append(g.all, b)
				s.retired = append(s.retired, *plane)
				g.dropWideFill(*plane)
				g.wideFrom[h][k] = *plane
				*plane = b
			}
		}
	}
	return nil
}

// wide reports whether expanded color's VDP1 buffers are in use: on
// the enhanced core once expanded color has activated
// (VDP2.wideActive).
func (g *gpuRenderer) wide() bool {
	return g.enhanced && g.vdp2.enhance.wideActive
}

// activateWide allocates expanded color's planes, erase counts, and
// fragment colors at its activation, before the activating entry is
// put, without waiting on the device. The region being filled is
// submitted first, so the records taken so far bind the buffers they
// were taken with and the new bindings start a round. No old buffer
// exists, so nothing is released and nothing waits.
func (g *gpuRenderer) activateWide() error {
	g.submitBatch()
	if g.failure != nil {
		return g.failure
	}
	return g.allocWide()
}

// allocWide gives expanded color's planes and erase counts, once in use
// (wide), the sizes the pair takes, and the fragment colors a word per
// fragment slot (bufferSizes), each one missing or shorter replaced.
// A replaced buffer is bound by the submissions in flight, so the last
// one is waited for before it is released. Every buffer allocated is
// zeroed by the next submission ahead of everything else (wideFill): a
// zeroed tag matches no pixel with the MSB set, so every pixel reads as
// its own 5-bit color.
func (g *gpuRenderer) allocWide() error {
	if !g.wide() {
		return nil
	}
	v := g.vdp2
	sz := bufferSizes(g.shift, gpuStagingRegions*g.batchRows*g.maxRowSlots, v.frame.width, v.DisplayHeight(), g.fbPixels, v.rowFactor(), v.sampleFactor(), true)
	want := []gpuGrowth{
		{&g.wideColors[0], sz.wideColorBytes, hostgpu.BufferWorking},
		{&g.wideColors[1], sz.wideColorBytes, hostgpu.BufferWorking},
		{&g.wideTags[0], sz.wideTagBytes, hostgpu.BufferWorking},
		{&g.wideTags[1], sz.wideTagBytes, hostgpu.BufferWorking},
		{&g.wideCounts[0], sz.wideEraseCountWords * 4, hostgpu.BufferWorking},
		{&g.wideCounts[1], sz.wideEraseCountWords * 4, hostgpu.BufferWorking},
		{&g.wideFrags, sz.wideFragmentWords * 4, hostgpu.BufferWorking},
	}
	waited := false
	for _, w := range want {
		old := *w.buf
		if old != nil && old.Size() >= w.size {
			continue
		}
		if old != nil && !waited && g.sub != 0 {
			if err := g.prog.Device.Wait(g.sub); err != nil {
				return err
			}
			waited = true
		}
		b, err := g.prog.Device.NewBuffer(w.size, w.kind)
		if err != nil {
			return err
		}
		if old != nil {
			g.releaseBuffer(old)
			g.dropWideFill(old)
		}
		*w.buf = b
		g.all = append(g.all, b)
		g.wideFill = append(g.wideFill, b)
	}
	return nil
}

// dropWideFill removes b from the buffers the next submission zeroes.
func (g *gpuRenderer) dropWideFill(b hostgpu.Buffer) {
	for i, f := range g.wideFill {
		if f == b {
			g.wideFill = append(g.wideFill[:i], g.wideFill[i+1:]...)
			return
		}
	}
}

// wideBind is expanded color's buffers the draws into half h bind: its
// color and tag planes, its erase counts, and the fragment colors, or
// the one-word buffers in their place while they are not allocated.
func (g *gpuRenderer) wideBind(h uint32) (colors, tags, counts, frags hostgpu.Buffer) {
	colors, tags, counts, frags = g.wideNone[0], g.wideNone[1], g.wideNone[2], g.wideNone[3]
	if g.wideColors[h&1] != nil {
		colors, tags, counts = g.wideColors[h&1], g.wideTags[h&1], g.wideCounts[h&1]
	}
	if g.wideFrags != nil {
		frags = g.wideFrags
	}
	return colors, tags, counts, frags
}

// syncPair brings the CPU pair up to date with the device pair
// through line: the entries and pages appended since the last take
// go into the region as one more record, the batch is submitted,
// every submission is waited for, both device halves are copied into
// pairStage in a submission waited for at once, and from it into
// the buffers they mirror. It runs at shift 0 alone, where both halves
// fit pairStage. The frame's last submission stays recorded, so
// endFrame still waits and reads the frame back.
func (g *gpuRenderer) syncPair(line int) {
	g.vdp1Line(line)
	g.submitBatch()
	if g.sub != 0 {
		if err := g.prog.Device.Wait(g.sub); err != nil {
			g.failure = err
		}
	}
	if g.failure != nil {
		return
	}
	if err := g.waitedSubmit(func(cmds hostgpu.Commands) {
		for h := range g.vdp1FB {
			cmds.Copy(g.pairStage, h*compute.VDP1FBSize, g.vdp1FB[h], 0, compute.VDP1FBSize)
		}
	}); err != nil {
		g.failure = err
		return
	}
	for h := range g.vdp1FB {
		copy(g.vdp1.physicalFB(uint32(h)), g.pairStage.Bytes()[h*compute.VDP1FBSize:(h+1)*compute.VDP1FBSize])
	}
}

// gpuLineFragments is the bound on the fragments one native line of an
// entry appends, op being the entry as the device draws it at the
// scale shift: two per step of each line drawn in the native line's
// place (generate) at native, a sprite row's N sub-rows at scale, and
// at scale a connecting line's or a segment's dots' squares: a
// connecting line is N sub-lines, each writing at most 2N - 1
// sub-dots per column of its OpDots columns (square.go), within
// 2N times its dots for each sub-line, and a segment is one such line.
func gpuLineFragments(op *draw.DrawOp, shift uint32) uint32 {
	n := uint32(1) << shift
	per := 2 * uint32(max(draw.OpDots(op), 1))
	switch draw.OpForm(op) {
	case draw.OpDistortedSprite, draw.OpPolygon:
		return per * n * n
	}
	return per * n
}

// gpuStepFragments is the bound on the fragments k native steps of one
// native line of an entry append at the scale shift, the steps being a
// connecting line's or a segment's native steps or a sprite row's
// native columns: 2N per column of each of the N sub-lines, the most
// sub-dots a column's squares hold (square.go), over at most 2N
// sub-steps in each step's block plus 5N more. A sub-step belongs to
// the native step whose block holds the far corner of its square
// along the native line's major axis, and the block is N sub-dots
// along it. A sub-line's end points lie in the blocks of the native
// line's, so when the native line spans at least 4 dots along its
// major axis the sub-line moves at least 3N/5 along that axis per N
// sub-steps and a block holds at most 2N of them; a shorter line has
// at most 7N - 4 sub-steps in all. The first and last steps take the
// sub-steps before and after the native line, which the 5N holds
// with the N - 1 columns past the last dot. A segment's leg and a
// sprite row hold N sub-dots per native step, well under it.
func gpuStepFragments(k, shift uint32) uint32 {
	n := uint32(1) << shift
	return 2 * n * n * (2*n*k + 5*n)
}

// putPieces puts a destination-reading entry op, dev as the device
// draws it, into the region in pieces whose fragment bound fits the
// round capacity, pushing the record rec and starting another where
// its pieces would pass it, so the encode can hold every round under
// the capacity. The pieces are pieces of the native entry, scaled
// when the renderer is enhanced, so each keeps the native line bounds
// generate reads. A native line fits the capacity at every scale for
// the ops the walk makes at native, and pieces are runs of whole
// lines, the entry's first-line start and last-line end staying with
// the pieces holding those lines. A native line whose bound passes the
// capacity, which only a scaled entry reaches, goes in pieces of its
// native steps (gpuStepFragments), each bounded by LineStart and
// LineEnd and ended where the walk's record ends the line
// (pieceEnd).
func (g *gpuRenderer) putPieces(s *gpuStaging, rec *gpuVDP1Line, op, dev *draw.DrawOp, class int) {
	lines := uint32(draw.OpLines(op))
	first, last := op.LineFrom, op.LineTo
	if last == 0 || last > lines {
		last = lines
	}
	var piece, scaled draw.DrawOp
	scale := func(p *draw.DrawOp) *draw.DrawOp {
		if !g.enhanced {
			return p
		}
		e := &g.vdp2.enhance
		deriveOp(&scaled, p, g.shift, e.half[p.Buffer&1], e.meshActive, wideOp(e.cfg, p))
		return &scaled
	}
	if perLine := gpuLineFragments(dev, g.shift); perLine <= g.fragmentCap {
		per := g.fragmentCap / perLine
		for from := first; from < last; from += per {
			to := min(from+per, last)
			piece = *op
			piece.LineFrom, piece.LineTo = from, to
			if from != first {
				piece.LineStart = 0
			}
			if to != last {
				piece.LineEnd = 0
			}
			g.putPiece(s, rec, scale(&piece), class, (to-from)*perLine)
		}
		return
	}
	n := uint32(1) << g.shift
	per := uint32(1)
	if c := g.fragmentCap / (2 * n * n); c > 7*n {
		per = (c - 5*n) / (2 * n)
	}
	steps := uint32(draw.OpDots(op))
	for l := first; l < last; l++ {
		a, end := uint32(0), steps
		if l == first {
			a = op.LineStart
		}
		open := l == last-1 && op.LineEnd != 0
		if open {
			end = min(op.LineEnd, steps)
		}
		for ; a < end; a += per {
			piece = *op
			piece.LineFrom, piece.LineTo = l, l+1
			piece.LineStart, piece.LineEnd = a, min(a+per, end)
			d := scale(&piece)
			if !open && !g.pieceEnd(d) {
				break
			}
			g.putPiece(s, rec, d, class, gpuStepFragments(piece.LineEnd-a, g.shift))
		}
	}
}

// pieceEnd ends d, a one-line piece of an entry split by its steps as
// the device draws it, where the walk's record ends the line, a line
// the walk completed: generate takes a piece's LineEnd in place of
// the record, so the record's cut at the second end code is applied
// here (draw.RecordedLineEnd, the line being the piece's own, the
// scaled row of a sprite). A kind with no records keeps its end. It
// reports whether the piece still holds a step; the pieces after one
// that does not hold none either.
func (g *gpuRenderer) pieceEnd(d *draw.DrawOp) bool {
	if draw.RecordStride(d) != 0 {
		end := draw.RecordedLineEnd(g.vdp1.lineRecords, d, int32(d.LineFrom))
		d.LineEnd = uint32(max(min(int32(d.LineEnd), end), 0))
	}
	return d.LineEnd > d.LineStart
}

// putPiece puts piece, whose fragment bound is bound, into the region
// in record rec, pushing rec and starting another first when the
// piece would pass the capacity.
func (g *gpuRenderer) putPiece(s *gpuStaging, rec *gpuVDP1Line, piece *draw.DrawOp, class int, bound uint32) {
	if rec.frags+bound > g.fragmentCap && rec.hasOps() {
		g.pushVDP1Line(s, rec)
		*rec = g.newVDP1Line(s)
		rec.buffer = piece.Buffer
	}
	g.putOp(s, piece, class)
	rec.ops[class][1] = s.opSlots[class]
	rec.addOp(piece, class)
	rec.frags += bound
}

// newVDP1Line starts a line record at the region's current slots.
func (g *gpuRenderer) newVDP1Line(s *gpuStaging) gpuVDP1Line {
	v := g.vdp1
	rec := gpuVDP1Line{erase: -1}
	rec.vram = [2]int{s.vdp1Slots, s.vdp1Slots}
	for h := range rec.fb {
		rec.fbCopy[h] = g.vdp2.pageCopyParams(v, uint32(h))
		rec.fb[h] = [2]int{s.fbSlots, s.fbSlots}
	}
	for c := range rec.ops {
		rec.ops[c] = [2]int{s.opSlots[c], s.opSlots[c]}
	}
	return rec
}

// hasBands reports whether the record holds a VRAM band or a frame
// buffer band.
func (r *gpuVDP1Line) hasBands() bool {
	return r.vram[1] > r.vram[0] || r.fb[0][1] > r.fb[0][0] || r.fb[1][1] > r.fb[1][0]
}

// pushVDP1Line appends the record when it holds a band or ops.
func (g *gpuRenderer) pushVDP1Line(s *gpuStaging, rec *gpuVDP1Line) {
	if rec.hasBands() || rec.hasOps() {
		s.lines = append(s.lines, *rec)
	}
}

// putOp writes op into the region's array of its class, once, the
// pass being the dispatch's (dispatchGenerate), and returns its
// slot. An array with no slot free, or none yet, is grown first
// (growOps); when that fails the failure is recorded, nothing is
// written, and the slot is -1.
func (g *gpuRenderer) putOp(s *gpuStaging, op *draw.DrawOp, class int) int {
	slot := s.opSlots[class]
	if slot == s.opCap[class] {
		if err := g.growOps(s, class); err != nil {
			g.failure = err
			return -1
		}
	}
	s.opSlots[class]++
	*(*draw.DrawOp)(unsafe.Pointer(&s.ops[class].Bytes()[slot*int(gpuOpSize)])) = *op
	if op.Pixel.SideMesh != 0 {
		// The mesh-op table, at the op's ordinal as the fragment keys
		// carry it (draw.LineKey), masked as the resolve masks it.
		s.meshOpsView[op.Seq>>5&(compute.MeshOpsWords-1)] |= 1 << (op.Seq & 31)
		s.meshOpsSet = true
	}
	return slot
}

// encodeVDP1 encodes the region's line records: the page copies and
// the rounds, in the records' order, splitting a round at an erase, a
// buffer change, or a band an op of the round reads.
func (g *gpuRenderer) encodeVDP1(cmds hostgpu.Commands, s *gpuStaging) {
	if len(s.lines) == 0 {
		return
	}
	if gpuVDP1CopyKinds*len(s.lines) > s.copyRows {
		rows := gpuVDP1CopyKinds * len(s.lines)
		b, err := g.prog.Device.NewBuffer(rows*int(unsafe.Sizeof(draw.PageCopyParams{})), hostgpu.BufferUpload)
		if err != nil {
			g.failure = err
			return
		}
		g.releaseBuffer(s.vdp1Copy)
		s.vdp1Copy, s.copyRows = b, rows
		g.all = append(g.all, b)
		if s.resolve != nil {
			b, err := g.prog.Device.NewBuffer(len(s.lines)*int(unsafe.Sizeof(draw.SideResolveParams{})), hostgpu.BufferUpload)
			if err != nil {
				g.failure = err
				return
			}
			g.releaseBuffer(s.resolve)
			s.resolve = b
			g.all = append(g.all, b)
		}
		if s.wideResolve != nil {
			b, err := g.prog.Device.NewBuffer(len(s.lines)*int(unsafe.Sizeof(draw.WideResolveParams{})), hostgpu.BufferUpload)
			if err != nil {
				g.failure = err
				return
			}
			g.releaseBuffer(s.wideResolve)
			s.wideResolve = b
			g.all = append(g.all, b)
		}
		if s.countParams != nil {
			b, err := g.prog.Device.NewBuffer(len(s.lines)*int(unsafe.Sizeof(draw.EraseCountParams{})), hostgpu.BufferUpload)
			if err != nil {
				g.failure = err
				return
			}
			g.releaseBuffer(s.countParams)
			s.countParams = b
			g.all = append(g.all, b)
		}
	}
	var round gpuVDP1Round
	for i := range s.lines {
		r := &s.lines[i]
		if r.erase >= 0 {
			g.flushVDP1(cmds, s, &round)
			g.dispatchGenerate(cmds, s, gpuEraseClass, 1, r.erase, r.erase+1, r.buffer, r.chunks[gpuEraseClass])
			// The counts advance in the same stage as the erase: the
			// erase writes the pair alone and the advance the counts
			// alone, and the barrier orders both before the next round.
			g.dispatchEraseCounts(cmds, s, i, r)
			cmds.Barrier()
			continue
		}
		if r.vram[1] > r.vram[0] {
			if round.open && r.band.intersects(&round.pages) {
				g.flushVDP1(cmds, s, &round)
			}
			g.encodeVDP1Copy(cmds, s, gpuVDP1CopyKinds*i, r.vram)
			cmds.Barrier()
		}
		// The CPU's frame buffer writes of the line land before the
		// line's ops, which drew over them on the walk, and after the
		// rounds before them, whose dots they may have written over.
		if r.fb[0][1] > r.fb[0][0] || r.fb[1][1] > r.fb[1][0] {
			g.flushVDP1(cmds, s, &round)
			for h := range r.fb {
				g.encodeFBCopy(cmds, s, gpuVDP1CopyKinds*i+1+h, uint32(h), r.fb[h], r.fbCopy[h])
			}
			cmds.Barrier()
		}
		if !r.hasOps() {
			continue
		}
		if round.open && (round.buffer != r.buffer || round.side != r.side) {
			g.flushVDP1(cmds, s, &round)
		}
		if round.open && round.frags+r.frags > g.fragmentCap {
			g.flushVDP1(cmds, s, &round)
		}
		if !round.open {
			round = gpuVDP1Round{open: true, ops: r.ops, buffer: r.buffer, side: r.side, resolve: r.resolve, first: i}
		} else {
			for c := range r.ops {
				round.ops[c][1] = r.ops[c][1]
			}
		}
		round.meshStamps = round.meshStamps || r.meshStamps
		if r.wide && !round.wide {
			round.wide = true
			round.wideResolve = r.wideResolve
		}
		round.frags += r.frags
		round.pages.union(&r.pages)
		for c := range r.chunks {
			round.chunks[c].union(r.chunks[c])
		}
	}
	g.flushVDP1(cmds, s, &round)
}

// flushVDP1 encodes the round: the stamp clear when the frame's list
// has restarted since the last round and the list clear when the
// round has destination-reading ops, the tag pass over each class,
// the write pass over each class, and the resolve when the round
// has fragments, a barrier between the stages, and closes it.
func (g *gpuRenderer) flushVDP1(cmds hostgpu.Commands, s *gpuStaging, round *gpuVDP1Round) {
	if !round.open {
		return
	}
	cleared := false
	if g.stampsStale {
		// The mesh stamps, the upper half of doubled stamps, are still
		// zero when no round has raised them since they were last
		// cleared, and then only the order stamps are cleared.
		n := g.stamps.Size() / 4
		if g.meshStampsClean {
			n /= 2
		}
		g.dispatchIndex(cmds, entryClearStamps, g.bind(g.stamps, g.heads, g.pool), n, 0, 0)
		g.meshStampsClean = g.stampsDoubled
		g.stampsStale = false
		cleared = true
	}
	if round.frags > 0 {
		g.dispatchIndex(cmds, entryClearLists, g.bind(g.stamps, g.heads, g.pool), g.heads.Size()/4, 0, 0)
		cleared = true
	}
	if cleared {
		cmds.Barrier()
	}
	for pass := 0; pass < 2; pass++ {
		for c := range round.ops {
			g.dispatchGenerate(cmds, s, c, pass, round.ops[c][0], round.ops[c][1], round.buffer, round.chunks[c])
		}
		cmds.Barrier()
	}
	if round.meshStamps {
		g.meshStampsClean = false
	}
	if round.frags > 0 {
		fb := g.vdp1FB[round.buffer&1]
		colors, tags, counts, frags := g.wideBind(round.buffer)
		switch {
		case round.side:
			rows := unsafe.Slice((*draw.SideResolveParams)(unsafe.Pointer(&s.resolve.Bytes()[0])), s.resolve.Size()/int(unsafe.Sizeof(draw.SideResolveParams{})))
			rows[round.first] = round.resolve
			if round.wide {
				rows[round.first].Wide = 1
			}
			g.dispatchIndex(cmds, entryResolveSide, g.bind(fb, colors, tags, counts, g.stamps, g.heads, g.pool, frags, s.meshOps, s.resolve), g.heads.Size()/4, uintptr(round.first), unsafe.Sizeof(round.resolve))
		case round.wide:
			rows := unsafe.Slice((*draw.WideResolveParams)(unsafe.Pointer(&s.wideResolve.Bytes()[0])), s.wideResolve.Size()/int(unsafe.Sizeof(draw.WideResolveParams{})))
			rows[round.first] = round.wideResolve
			g.dispatchIndex(cmds, entryResolveWide, g.bind(fb, colors, tags, counts, g.stamps, g.heads, g.pool, frags, s.meshOps, s.wideResolve), g.heads.Size()/4, uintptr(round.first), unsafe.Sizeof(round.wideResolve))
		default:
			g.dispatchIndex(cmds, entryResolve, g.bind(fb, g.stamps, g.heads, g.pool), g.heads.Size()/4, 0, 0)
		}
		cmds.Barrier()
	}
	round.open = false
}

// generateEntry is the entry point that draws class's ops in the pass,
// the tag pass (0) or the write pass (1) of the class's kind
// (gpuGenerateEntries), or the erase entry for the erase class in
// either.
func generateEntry(class, pass int) int {
	if class == gpuEraseClass {
		return entryGenerateErase
	}
	return gpuGenerateEntries[class/2][pass]
}

// dispatchGenerate draws the ops at slots [from, to) of the class's
// array into the frame buffer in the pass (generateEntry), a group of
// threads across per op, the op as the group's params row. chunks is
// the ops' chunks, from which and the op count the device sizes the
// group (GroupThreads).
func (g *gpuRenderer) dispatchGenerate(cmds hostgpu.Commands, s *gpuStaging, class, pass, from, to int, buffer uint32, chunks gpuChunks) {
	if to <= from {
		return
	}
	threads := g.prog.Device.GroupThreads(hostgpu.GroupLoad{OpCount: to - from, MaxChunks: chunks.most, SumChunks: chunks.sum})
	rec := hostgpu.Dispatch{
		BoundX:       uint32(threads),
		BoundY:       uint32(to - from),
		ParamsOffset: uint32(from) * uint32(gpuOpSize),
		ParamsStride: uint32(gpuOpSize),
	}
	entry := generateEntry(class, pass)
	colors, tags, counts, frags := g.wideBind(buffer)
	g.dispatch(cmds, entry, g.bind(g.vdp1VRAM, g.vdp1FB[buffer&1], g.stamps, g.heads, g.pool, s.rec, colors, tags, counts, frags, s.ops[class]), rec, [2]int{threads, to - from})
}

// dispatchEraseCounts advances the erase counts of the groups the erase
// of record i covers (draw.AdvanceEraseCounts), a thread per group, the
// params row the record's own.
func (g *gpuRenderer) dispatchEraseCounts(cmds hostgpu.Commands, s *gpuStaging, i int, r *gpuVDP1Line) {
	if r.countGroups == 0 || g.wideCounts[r.buffer&1] == nil {
		return
	}
	rows := unsafe.Slice((*draw.EraseCountParams)(unsafe.Pointer(&s.countParams.Bytes()[0])), s.countParams.Size()/int(unsafe.Sizeof(draw.EraseCountParams{})))
	rows[i] = r.counts
	g.dispatchIndex(cmds, entryAdvanceEraseCounts, g.bind(g.wideCounts[r.buffer&1], s.countParams), r.countGroups, uintptr(i), unsafe.Sizeof(r.counts))
}

// gpuFragmentPoolWords is the fragment pool's length, the capacity
// of a round's destination-reading dots.
const gpuFragmentPoolWords = 1 << 21

// encodeVDP1Copy copies the band's staged VDP1 pages, the store slots
// [start, end), into the device VRAM: one thread per word, the params
// row the record's index.
func (g *gpuRenderer) encodeVDP1Copy(cmds hostgpu.Commands, s *gpuStaging, row int, slots [2]int) {
	n := slots[1] - slots[0]
	if n == 0 {
		return
	}
	if row >= s.copyRows {
		g.failure = fmt.Errorf("VDP1 line record %d past the copy params rows", row)
		return
	}
	params := unsafe.Slice((*draw.PageCopyParams)(unsafe.Pointer(&s.vdp1Copy.Bytes()[0])), s.copyRows)
	params[row] = draw.PageCopyParams{Base: uint32(slots[0])}
	g.dispatchIndex(cmds, entryCopyVDP1, g.bind(g.vdp1VRAM, s.vdp1, s.vdp1Table, s.vdp1Copy), n*compute.PageWords, uintptr(row), unsafe.Sizeof(params[0]))
}

// encodeFBCopy copies the bytes the CPU wrote into frame buffer half
// half, the staged pages at store slots [start, end) under their
// masks, into the device half: one thread per native byte, which
// writes its block at scale, the params row the record's own, p with
// the band's base.
func (g *gpuRenderer) encodeFBCopy(cmds hostgpu.Commands, s *gpuStaging, row int, half uint32, slots [2]int, p draw.PageCopyParams) {
	n := slots[1] - slots[0]
	if n == 0 {
		return
	}
	if row >= s.copyRows {
		g.failure = fmt.Errorf("VDP1 line record %d past the copy params rows", row)
		return
	}
	params := unsafe.Slice((*draw.PageCopyParams)(unsafe.Pointer(&s.vdp1Copy.Bytes()[0])), s.copyRows)
	p.Base = uint32(slots[0])
	params[row] = p
	g.dispatchIndex(cmds, entryCopyFB, g.bind(g.vdp1FB[half&1], s.fbStore, s.fbMasks, s.fbTable, s.vdp1Copy), n*compute.PageBytes, uintptr(row), unsafe.Sizeof(params[0]))
}
