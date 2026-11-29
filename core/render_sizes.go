// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"math/bits"

	"github.com/user-none/erings/core/compute"
	"github.com/user-none/erings/core/compute/draw"
)

// renderSizes is the length of each renderer-owned buffer. A renderer
// allocates the buffers it has at these lengths and grows one when a
// frame needs more than it holds; none shrinks.
type renderSizes struct {
	layerWords       int // a layer buffer, words
	lineColorBytes   int // a rotation screen's line color buffer, bytes
	framebufferWords int // the output frame buffer, words
	rowRecords       int // the GPU renderer's row records, one per row slot
	copyRows         int // the GPU renderer's page copy params rows, two per native row slot
	pairBytes        int // a half of the VDP1 pair, bytes, the side samples included
	stamps           int // the order stamps, words, the mesh stamps included
	heads            int // the fragment list heads, words
	pool             int // the fragment pool, words

	// Expanded color's VDP1 buffers once it has activated, 0 before: a
	// half's color plane and tag plane, a word per 16-bit pixel of the
	// half, its erase counts, a word per erase group of its native
	// layout, the side samples sharing their pixel's group, and the
	// fragment colors, a word per fragment slot of the pool.
	wideColorBytes      int
	wideTagBytes        int
	wideEraseCountWords int
	wideFragmentWords   int
}

// bufferSizes gives the length of every renderer-owned buffer at the
// scale shift for a renderer holding slots row slots, a frame width
// dots wide with height displayed rows, a VDP1 frame buffer mode of
// fbPixels pixels at their finest addressing, the pair's row factor
// (VDP2.rowFactor), 2 when a half holds every row of the doubled Y
// range, which doubles the pair and the stamps and heads that hold one
// entry per pair pixel, and the pair's sample factor
// (VDP2.sampleFactor), 2 once mesh transparency has activated, which
// doubles the pair and the stamps so their upper halves hold the side
// samples and the mesh stamps. A row slot is a row of the layer and
// line color buffers, so those hold the rows a renderer has between
// their setup and their render, never a whole frame. The dynamic
// buffers are rounded up to a power of two, the mask their helpers
// need, so a doubled buffer's upper half starts at exactly half its
// length. wide is set once expanded color has activated
// (VDP2.wideActive), which sizes its planes by the pair, so the side
// samples' colors and tags land in the planes' upper halves, and its
// erase counts by the row factor alone, since side samples share them.
func bufferSizes(shift uint32, slots, width, height, fbPixels, rowFactor, sampleFactor int, wide bool) renderSizes {
	rows := slots * (width << shift)
	area := 2 * shift
	s := renderSizes{
		layerWords:       pow2(rows),
		lineColorBytes:   pow2(rows),
		framebufferWords: pow2((width << shift) * (height << shift)),
		rowRecords:       slots,
		copyRows:         2 * (slots >> shift),
		pairBytes:        compute.VDP1FBSize * rowFactor * sampleFactor << area,
		stamps:           pow2(fbPixels*rowFactor<<area) * sampleFactor,
		heads:            compute.VDP1FBSize / 2 * rowFactor << area,
		pool:             gpuFragmentPoolWords,
	}
	if wide {
		s.wideColorBytes = 2 * s.pairBytes
		s.wideTagBytes = 2 * s.pairBytes
		s.wideEraseCountWords = compute.VDP1FBSize / draw.EraseGroupBytes * rowFactor
		s.wideFragmentWords = s.pool / draw.FragmentWords
	}
	return s
}

// pow2 is the smallest power of two at or above n, 1 for n below 2.
func pow2(n int) int {
	if n < 2 {
		return 1
	}
	return 1 << bits.Len(uint(n-1))
}
