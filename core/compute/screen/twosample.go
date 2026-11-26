// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package screen

import "github.com/user-none/erings/core/compute"

// The second composite of a row whose dots have two samples (mesh
// transparency): the first composite writes what the hardware shows,
// from the main sprite samples and the layer rows as drawn, and the
// second composites the row again from the side sprite samples and the
// layer rows' complements, what a dot of the opposite parity shows, and
// averages the two in place. Compositing each sample in full keeps
// every rule of the composite for each, which averaging the samples'
// colors before compositing would not where color offset clamps.

// SideBuildInputs are the buffers the builder reads and writes: the
// layer rows, each layer's checker flags (compute.LayerFlags), and the
// row flags.
type SideBuildInputs struct {
	Layers   [6]compute.Layer
	Flags    [6]compute.LayerFlags
	RowFlags compute.RowFlags
}

// SideBuildParams is the builder's row: the row's dots at the scale,
// its row slot, its record's flag row and row flag index, the native
// dots per flag row, the scale shift, and per layer buffer whether the
// layer's detection ran for the row (1) or not (0).
type SideBuildParams struct {
	Width     int32
	Slot      int32
	FlagRow   int32
	FlagWidth int32
	Shift     uint32
	Checked   [6]uint32
}

// SideBuildRing is the sub-dots a builder row keeps the original words
// of: one native dot at the largest scale.
const SideBuildRing = 16

// SideRing is the original words of a layer row's last SideBuildRing
// sub-dots, by sub-dot modulo SideBuildRing.
type SideRing struct {
	Words [SideBuildRing]uint32
}

// SideBuildState is the builder's row state across the software
// schedule's calls on a row: a SideRing per layer.
type SideBuildState struct {
	Ring [6]SideRing
}

// The checker flag values (compute.LayerFlags), from the dot data:
// a dot of no checker, an opaque pattern dot, and a transparent hole.
const (
	CheckerNone    = 0
	CheckerPattern = 1
	CheckerHole    = 2
)

// BuildSideSpan turns dots [x0, x1) of each checked layer row of a
// slot whose record's row flag is 2 into its complement, in place,
// after the first composite: a pattern dot becomes transparent; a hole
// takes the fill, the mean of the colors of its horizontal neighbors,
// N sub-dots away in the same sub-row, that are pattern dots with a
// word, with the priority and color calculation of the left one when
// it is one and the right one otherwise; an unflagged dot is
// unchanged. A neighbor is read as it was before the builder changed
// it: the left one from the row state, the right one before the walk
// reaches it, so a thread takes the whole row, as the gradation's
// does. Entry point.
func BuildSideSpan(in *SideBuildInputs, p *SideBuildParams, st *SideBuildState, x0, x1 int32) {
	if in.RowFlags[p.FlagRow] != 2 {
		return
	}
	if p.Checked[0] != 0 {
		buildSideLayer(in.Layers[0], in.Flags[0], p, &st.Ring[0], x0, x1)
	}
	if p.Checked[1] != 0 {
		buildSideLayer(in.Layers[1], in.Flags[1], p, &st.Ring[1], x0, x1)
	}
	if p.Checked[2] != 0 {
		buildSideLayer(in.Layers[2], in.Flags[2], p, &st.Ring[2], x0, x1)
	}
	if p.Checked[3] != 0 {
		buildSideLayer(in.Layers[3], in.Flags[3], p, &st.Ring[3], x0, x1)
	}
	if p.Checked[4] != 0 {
		buildSideLayer(in.Layers[4], in.Flags[4], p, &st.Ring[4], x0, x1)
	}
	if p.Checked[5] != 0 {
		buildSideLayer(in.Layers[5], in.Flags[5], p, &st.Ring[5], x0, x1)
	}
}

// buildSideLayer is BuildSideSpan over one layer row, its flags, and
// its ring of original words.
func buildSideLayer(layer compute.Layer, flags compute.LayerFlags, p *SideBuildParams, ring *SideRing, x0, x1 int32) {
	n := int32(1) << p.Shift
	row := uint32(p.Slot * p.Width)
	frow := uint32(p.FlagRow * p.FlagWidth)
	for x := x0; x < x1; x++ {
		orig := layer[row+uint32(x)]
		native := x >> p.Shift
		switch flags.U8(frow + uint32(native)) {
		case CheckerPattern:
			layer[row+uint32(x)] = 0
		case CheckerHole:
			var r, g, b, count, pick uint32
			if x-n >= 0 && flags.U8(frow+uint32(native-1)) == CheckerPattern {
				if left := ring.Words[(x-n)&(SideBuildRing-1)]; left != 0 {
					r, g, b, count, pick = ColorR(left), ColorG(left), ColorB(left), 1, left
				}
			}
			if x+n < p.Width && flags.U8(frow+uint32(native+1)) == CheckerPattern {
				if right := layer[row+uint32(x+n)]; right != 0 {
					r, g, b = r+ColorR(right), g+ColorG(right), b+ColorB(right)
					if count == 0 {
						pick = right
					}
					count++
				}
			}
			if count != 0 {
				layer[row+uint32(x)] = pick&^ColorMask | PackColor(r/count, g/count, b/count)
			}
		}
		ring.Words[x&(SideBuildRing-1)] = orig
	}
}

// CompositeSideSpan composes the second composite of dots [x0, x1) of
// the row whose params are p and averages it with the first: it does
// nothing when the record of the row's slot (p.Y shifted right by
// p.ScaleShift) takes one composite (rowFlags 0).
// Otherwise it takes the dots SideChunk at a time, skipping a chunk
// whose cell in the record's row of the side cells is 0, where the
// second composite would equal the first: it saves the chunk's first
// composite values from the output, runs CompositeSpan over the chunk,
// which stores the second composite's values in the same places, and
// stores the mean of each pair, each 8-bit channel to the floor of the
// mean, at the row and, under the field bootstrap, at the other field's
// row, as the composite does. Equal values keep their value. A chunk
// runs CompositeSpan's row setup once for all its dots, and lies in one
// cell, since a cell is CellDots native dots at the scale and a chunk
// starts at a multiple of SideChunk. p is the first composite's params,
// with the sprite read moved to the side samples where the row's sprite
// read can reach them. Entry point: the software renderer calls it per
// row, the GPU per chunk.
func CompositeSideSpan(in *CompositeInputs, out compute.Framebuffer, rowFlags compute.RowFlags, cells compute.SideCells, p *CompositeParams, x0, x1 int32) {
	shift := p.ScaleShift
	if rowFlags[p.Y>>shift] == 0 {
		return
	}
	width := p.Width
	rowBase := uint32(p.FBRow * width)
	otherBase := uint32((p.FBRow ^ int32(p.FieldBootstrap)) * width)
	cellRow := (p.Y >> shift) * SideCellCols(width>>shift)
	boot := p.FieldBootstrap != 0
	var first [SideChunk]uint32
	for x := x0; x < x1; x += SideChunk {
		if cells[cellRow+(x>>shift)/CellDots] == 0 {
			continue
		}
		n := min(SideChunk, x1-x)
		for k := int32(0); k < n; k++ {
			first[k] = out[rowBase+uint32(x+k)]
		}
		CompositeSpan(in, out, p, x, x+n)
		for k := int32(0); k < n; k++ {
			second := out[rowBase+uint32(x+k)]
			v := first[k]&second + ((first[k]^second)&0xFEFEFEFE)>>1
			out[rowBase+uint32(x+k)] = v
			if boot {
				out[otherBase+uint32(x+k)] = v
			}
		}
	}
}

// SideChunk is the dots the second composite takes at a time
// (CompositeSideSpan), the GPU's segment for it: a cell's width, so a
// chunk's dots share CompositeSpan's row setup while the GPU still has
// a thread per cell.
const SideChunk = CellDots

// SideCellCols is the cells of a row width native dots wide, the words
// of a record row of the side cells (compute.SideCells).
func SideCellCols(width int32) int32 {
	return (width + CellDots - 1) / CellDots
}
