// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/user-none/erings/core/compute/screen"
	"github.com/user-none/erings/internal/hostgpu"
)

// The checker scenes draw NBG0 (or RBG0) from a map described here, so
// a test knows each source dot's opacity without the renderer: the
// scene's characters (16-color, 8 hex dots per row, 0 transparent) at
// character numbers chkCharBase onward, and the cells of the 2 by 2
// plane map, each plane one page at map number chkMaps[plane].
const chkCharBase = 0x2100

var chkMaps = [4]uint32{8, 9, 10, 11}

// The scene's characters by index.
const (
	chkBlank = iota
	chkDrain
	chkDrainLow
	chkFull
	chkFullLow
	chkP0
	chkP1
	chkDot
	chkHole
	chkHStripes
	chkVStripes
	chkDiagonal
	chkDrainInv
	chkDrainLowInv
	chkBar5
	chkBar4
	chkBar3
	chkStrip
	chkStripMixed
	chkStripShort
	chkStripFramed
	chkStripBody
	chkChars
)

// chkCharRows returns the rows of each scene character. The drain
// characters are SFA2's health bar drain (character 0x399F) and the
// row of cells below it, with the bar's border rows; the full ones its
// full section (0x39B2). P0 and P1 are the two phases of a whole-cell
// checker. The bar characters are SFA2's LEVEL bar (0x396D, 0x3965,
// 0x395B), checkers 5, 4, and 3 rows tall between solid rows. The
// strip characters are a checker 2 rows tall between solid rows, as
// WW7's special bar narrows to: whole-cell, with its pattern dots in
// two colors, and 4 dots wide. The framed strip is a 3-row checker
// starting beside a solid frame column of another color, holes in its
// first column, as SFA2's second LEVEL bar starts, with the body cells
// that continue it. The rest are art a checker test must reject.
func chkCharRows() [chkChars][8]string {
	var c [chkChars][8]string
	fill := func(i int, rows ...string) {
		for r := range 8 {
			c[i][r] = rows[r%len(rows)]
		}
	}
	fill(chkBlank, "00000000")
	c[chkDrain] = [8]string{"ffffffff", "eeeeeeee", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b"}
	c[chkDrainLow] = [8]string{"b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "eeeeeeee", "ffffffff"}
	c[chkFull] = [8]string{"ffffffff", "eeeeeeee", "dddddddd", "dddddddd", "dddddddd", "dddddddd", "dddddddd", "dddddddd"}
	c[chkFullLow] = [8]string{"dddddddd", "dddddddd", "dddddddd", "dddddddd", "dddddddd", "dddddddd", "eeeeeeee", "ffffffff"}
	fill(chkP0, "b0b0b0b0", "0b0b0b0b")
	fill(chkP1, "0b0b0b0b", "b0b0b0b0")
	fill(chkDot, "00000000")
	c[chkDot][3] = "000b0000"
	fill(chkHole, "dddddddd")
	c[chkHole][3] = "ddd0dddd"
	fill(chkHStripes, "bbbbbbbb", "00000000")
	fill(chkVStripes, "b0b0b0b0")
	for y := range 8 {
		var row [8]byte
		for x := range 8 {
			row[x] = 'b'
			if (x+y)%4 == 0 {
				row[x] = '0'
			}
		}
		c[chkDiagonal][y] = string(row[:])
	}
	c[chkDrainInv] = [8]string{"ffffffff", "eeeeeeee", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0"}
	c[chkDrainLowInv] = [8]string{"0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "eeeeeeee", "ffffffff"}
	c[chkBar5] = [8]string{"00000000", "44444444", "44444444", "e0e0e0e0", "0e0e0e0e", "e0e0e0e0", "0e0e0e0e", "e0e0e0e0"}
	c[chkBar4] = [8]string{"00000000", "33333333", "33333333", "e0e0e0e0", "0e0e0e0e", "e0e0e0e0", "0e0e0e0e", "33333333"}
	c[chkBar3] = [8]string{"00000000", "22222222", "22222222", "e0e0e0e0", "0e0e0e0e", "e0e0e0e0", "22222222", "22222222"}
	c[chkStrip] = [8]string{"00000000", "dddddddd", "b0b0b0b0", "0b0b0b0b", "dddddddd", "00000000", "00000000", "00000000"}
	c[chkStripMixed] = [8]string{"00000000", "dddddddd", "b0c0b0c0", "0b0c0b0c", "dddddddd", "00000000", "00000000", "00000000"}
	c[chkStripShort] = [8]string{"00000000", "dddddddd", "d0b0b0dd", "db0b0ddd", "dddddddd", "00000000", "00000000", "00000000"}
	c[chkStripFramed] = [8]string{"00000000", "44444444", "40b0b0b0", "4b0b0b0b", "40b0b0b0", "44444444", "00000000", "00000000"}
	c[chkStripBody] = [8]string{"00000000", "44444444", "b0b0b0b0", "0b0b0b0b", "b0b0b0b0", "44444444", "00000000", "00000000"}
	return c
}

// chkCell is one map cell: a scene character, its flips, and its
// palette (1 when 0).
type chkCell struct {
	ch   int
	h, v bool
	pal  uint16
}

// chkScene is a map of scene cells by (column, row) over the 128 by
// 128 cell map; a cell not named is blank.
type chkScene struct {
	chars [chkChars][8]string
	cells map[[2]int]chkCell
}

func newChkScene() *chkScene {
	return &chkScene{chars: chkCharRows(), cells: map[[2]int]chkCell{}}
}

// put places character ch over cells [cx0, cx1) by [cy0, cy1).
func (s *chkScene) put(cx0, cy0, cx1, cy1 int, c chkCell) {
	for cy := cy0; cy < cy1; cy++ {
		for cx := cx0; cx < cx1; cx++ {
			s.cells[[2]int{cx & 127, cy & 127}] = c
		}
	}
}

// dot reports whether source dot (sx, sy) of the map is opaque, the
// position wrapped to the map's 1024 dots each way, and its color for
// the rule's one-color test: its palette number above its dot color.
func (s *chkScene) dot(sx, sy int) (bool, uint32) {
	sx, sy = sx&1023, sy&1023
	c := s.cells[[2]int{sx >> 3, sy >> 3}]
	dx, dy := sx&7, sy&7
	if c.h {
		dx = 7 - dx
	}
	if c.v {
		dy = 7 - dy
	}
	pal := uint32(c.pal)
	if pal == 0 {
		pal = 1
	}
	d := s.chars[c.ch][dy][dx]
	return d != '0', pal<<11 | uint32(chkNibble(d))
}

// chkNibble is the value of a hex digit.
func chkNibble(c byte) byte {
	if c >= 'a' {
		return c - 'a' + 10
	}
	return c - '0'
}

// writeChars writes the scene's characters.
func (s *chkScene) writeChars(v *VDP2) {
	for i, rows := range s.chars {
		base := uint32(chkCharBase+i) * 0x20
		for y, row := range rows {
			for b := range 4 {
				v.WriteVRAM(base+uint32(y*4+b), chkNibble(row[2*b])<<4|chkNibble(row[2*b+1]))
			}
		}
	}
}

// writeMap writes the scene's characters and its four planes as 2-word
// pattern names.
func (s *chkScene) writeMap(v *VDP2) {
	s.writeChars(v)
	for cy := range 128 {
		for cx := range 128 {
			c := s.cells[[2]int{cx, cy}]
			pal := c.pal
			if pal == 0 {
				pal = 1
			}
			msw := pal
			if c.h {
				msw |= 0x4000
			}
			if c.v {
				msw |= 0x8000
			}
			plane := cx/64 + 2*(cy/64)
			e := chkMaps[plane]*0x4000 + uint32(((cy%64)*64+cx%64)*4)
			v.WriteVRAM16(e, msw)
			v.WriteVRAM16(e+2, uint16(chkCharBase+c.ch))
		}
	}
}

// chkNBG0 enables NBG0 as a 16-color 1x1 cell screen of 2-word pattern
// names on the scene's planes, priority 7, scrolled to (sx, sy).
func chkNBG0(v *VDP2, sx, sy int) {
	benchRegOr(v, vdp2BGON, 0x0001)
	benchReg(v, vdp2CHCTLA, 0x0000)
	benchReg(v, vdp2PNCN0, 0x0000)
	benchReg(v, vdp2PLSZ, 0x0000)
	benchReg(v, vdp2MPOFN, 0x0000)
	benchReg(v, vdp2MPABN0, uint16(chkMaps[1]<<8|chkMaps[0]))
	benchReg(v, vdp2MPCDN0, uint16(chkMaps[3]<<8|chkMaps[2]))
	benchRegOr(v, vdp2PRINA, 7)
	benchReg(v, vdp2SCXIN0, uint16(sx&0x7FF))
	benchReg(v, vdp2SCYIN0, uint16(sy&0x7FF))
}

// chkAt is a scene's dot at a source position: whether it is opaque
// and its color.
type chkAt func(x, y int) (bool, uint32)

// chkRule is the checker rule written plainly: the flag of the dot at
// (x, y) of a scene, 1 for a pattern dot, 2 for a hole, when some 4 by
// 4 block containing it, at any position, is a 50% checker, or failing
// that some 2-row by 8-column block containing it is a 50% checker
// whose opaque dots all have one color.
func chkRule(at chkAt, x, y int) byte {
	c, _ := at(x, y)
	flag := byte(2)
	if c {
		flag = 1
	}
	match := func(i, j int) bool {
		o, _ := at(x+i, y+j)
		return o == (c != ((i+j)&1 != 0))
	}
	for oy := -3; oy <= 0; oy++ {
		for ox := -3; ox <= 0; ox++ {
			ok := true
			for j := oy; j < oy+4 && ok; j++ {
				for i := ox; i < ox+4 && ok; i++ {
					ok = match(i, j)
				}
			}
			if ok {
				return flag
			}
		}
	}
	for oy := -1; oy <= 0; oy++ {
		for ox := -7; ox <= 0; ox++ {
			ok, have, cc := true, false, uint32(0)
			for j := oy; j < oy+2 && ok; j++ {
				for i := ox; i < ox+8 && ok; i++ {
					o, col := at(x+i, y+j)
					ok = match(i, j)
					if ok && o {
						if !have {
							have, cc = true, col
						}
						ok = col == cc
					}
				}
			}
			if ok {
				return flag
			}
		}
	}
	return 0
}

// chkResult is one rendered frame: per native row, the layer's checker
// flags, nil where the row's detection was off, and the frame.
type chkResult struct {
	flags [][]byte
	frame []byte
}

// chkRender renders two frames of v at the scale shift with mesh
// transparency as given and returns the second, keeping layer's flags
// per row. The first frame's top row reads the vertical scroll latched
// before the scene's registers were written, so only the second frame
// shows the scene as set. Before each row the flag row is filled with
// 0xFF, and a row with detection on must have written every native
// dot's flag and marked exactly the side cells holding a checker dot.
func chkRender(t *testing.T, v *VDP2, shift uint32, mesh bool, layer int) chkResult {
	t.Helper()
	return chkRenderConfig(t, v, enhanceConfig{shift: shift, meshVDP1: mesh, meshVDP2: mesh}, layer)
}

// chkRenderConfig is chkRender at enhancement configuration cfg, the
// flags kept when cfg's VDP2 part is on.
func chkRenderConfig(t *testing.T, v *VDP2, cfg enhanceConfig, layer int) chkResult {
	t.Helper()
	v.setEnhance(cfg)
	e := newEnhancedRenderer(v, NewVDP1(NewSCU()))
	defer e.close()
	var res chkResult
	for range 2 {
		res = chkFrame(t, v, e, cfg.meshVDP2, layer)
	}
	return res
}

// chkFrame renders one frame for chkRender.
func chkFrame(t *testing.T, v *VDP2, e *enhancedRenderer, mesh bool, layer int) chkResult {
	t.Helper()
	var res chkResult
	v.BeginFrame()
	e.beginFrame()
	width := int(v.frame.width)
	for y := range int(v.ActiveLines()) {
		beginRow(v, e, y, vdp1FBView{})
		if mesh {
			for i := range width {
				e.build.Flags[layer][i] = 0xFF
			}
		}
		e.renderLine(y)
		var row []byte
		on := false
		if mesh && v.lineActive {
			if layer < 4 {
				on = e.rows[0].NBG[layer].Screen.Checker
			} else {
				on = e.rows[0].RBG[layer-4].Screen.Checker
			}
		}
		if on {
			row = bytes.Clone(e.build.Flags[layer][:width])
			if i := bytes.IndexByte(row, 0xFF); i >= 0 {
				t.Fatalf("row %d: native dot %d's flag was not written", y, i)
			}
			// No VDP1 frame buffer is read, so the record's side cells
			// are the cells holding a checker dot of some layer.
			checked, _ := checkedLayers(&e.rows[0])
			for c := range int(screen.SideCellCols(int32(width))) {
				flagged := false
				for l := range checked {
					if checked[l] != 0 {
						dots := e.build.Flags[l][c*screen.CellDots : min(c*screen.CellDots+screen.CellDots, width)]
						flagged = flagged || slices.ContainsFunc(dots, func(b byte) bool { return b != 0 })
					}
				}
				if got := e.cells[c] != 0; got != flagged {
					t.Fatalf("row %d: cell %d marked %v, want %v", y, c, got, flagged)
				}
			}
		}
		res.flags = append(res.flags, row)
		v.EndLine()
	}
	e.endDisplay()
	v.EndFrame()
	e.endFrame()
	res.frame = bytes.Clone(e.framebuffer()[:e.framebufferStride()*e.displayHeight()])
	return res
}

// chkMatch holds the rows of res from first on to detection on and
// their flags to the rule over op, the source dot of screen dot (x, y)
// being src(x, y), and returns the pattern dots and holes flagged.
func chkMatch(t *testing.T, res chkResult, first int, op chkAt, src func(x, y int) (int, int)) (pattern, holes int) {
	t.Helper()
	for y := first; y < len(res.flags); y++ {
		row := res.flags[y]
		if row == nil {
			t.Fatalf("row %d: detection off", y)
		}
		for x, got := range row {
			sx, sy := src(x, y)
			if want := chkRule(op, sx, sy); got != want {
				t.Fatalf("row %d dot %d (source %d, %d): flag %d, want %d", y, x, sx, sy, got, want)
			}
			switch got {
			case 1:
				pattern++
			case 2:
				holes++
			}
		}
	}
	return pattern, holes
}

// chkFeatures is the scene the detection tests read: SFA2's drain and
// full section, a checker across flipped cells with differing
// palettes, art the rule rejects, and checker blocks across the plane
// corner and the map's wrap corner, each block's planes in their own
// palette.
func chkFeatures() *chkScene {
	s := newChkScene()
	s.put(4, 2, 14, 3, chkCell{ch: chkDrain})
	s.put(4, 3, 14, 4, chkCell{ch: chkDrainLow})
	s.put(14, 2, 18, 3, chkCell{ch: chkFull})
	s.put(14, 3, 18, 4, chkCell{ch: chkFullLow})

	s.put(20, 6, 21, 7, chkCell{ch: chkP0})
	s.put(21, 6, 22, 7, chkCell{ch: chkP1, h: true, pal: 2})
	s.put(20, 7, 21, 8, chkCell{ch: chkP1, v: true, pal: 3})
	s.put(21, 7, 22, 8, chkCell{ch: chkP0, h: true, v: true, pal: 4})

	s.put(4, 10, 5, 11, chkCell{ch: chkDot})
	s.put(6, 10, 7, 11, chkCell{ch: chkHole})
	s.put(8, 10, 9, 11, chkCell{ch: chkHStripes})
	s.put(10, 10, 11, 11, chkCell{ch: chkVStripes})
	s.put(12, 10, 14, 11, chkCell{ch: chkDiagonal})
	s.put(12, 11, 14, 12, chkCell{ch: chkDiagonal, h: true})

	s.put(4, 14, 10, 15, chkCell{ch: chkBar5})
	s.put(10, 14, 16, 15, chkCell{ch: chkBar4})
	s.put(16, 14, 19, 15, chkCell{ch: chkBar3})

	s.put(4, 16, 10, 17, chkCell{ch: chkStrip})
	s.put(12, 16, 18, 17, chkCell{ch: chkStripMixed})
	s.put(20, 16, 21, 17, chkCell{ch: chkStripShort})

	s.put(4, 18, 5, 19, chkCell{ch: chkStripFramed})
	s.put(5, 18, 7, 19, chkCell{ch: chkStripBody})

	for _, c := range [][2]int{{62, 62}, {126, 126}} {
		for q := range 4 {
			cx, cy := c[0]+2*(q&1), c[1]+(q&2)
			s.put(cx, cy, cx+2, cy+2, chkCell{ch: chkP0, pal: uint16(1 + q)})
		}
	}
	return s
}

// TestCheckerDetection holds the NBG checker detection to the rule at
// scale shifts 0 to 2 over the features scene scrolled to show each
// feature: every row on, and each native dot's flag the rule's over
// the map's opacity, which takes the flips and the planes from the
// scene's description. At the origin it also holds the drain's checker
// dots flagged, edge rows included, and the border rows, the full
// section, and the rejected art unflagged.
func TestCheckerDetection(t *testing.T) {
	scrolls := []struct {
		name   string
		sx, sy int
	}{
		{"origin", 0, 0},
		{"odd scroll", 3, 5},
		{"plane corner", 512 - 160, 512 - 112},
		{"map wrap", 1024 - 160, 1024 - 112},
	}
	s := chkFeatures()
	for _, sc := range scrolls {
		for shift := uint32(0); shift <= 2; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", sc.name, shift), func(t *testing.T) {
				v := benchVDP2()
				s.writeMap(v)
				chkNBG0(v, sc.sx, sc.sy)
				res := chkRender(t, v, shift, true, 0)
				pattern, holes := chkMatch(t, res, 0, s.dot, func(x, y int) (int, int) { return x + sc.sx, y + sc.sy })
				if pattern == 0 || holes == 0 {
					t.Fatalf("%d pattern dots and %d holes flagged, want both", pattern, holes)
				}
				if sc.sx != 0 || sc.sy != 0 {
					return
				}
				for y := 16; y < 32; y++ {
					for x := 32; x < 144; x++ {
						inDrain := x < 112 && y >= 18 && y < 30
						if got := res.flags[y][x]; (got != 0) != inDrain {
							t.Fatalf("drain row %d dot %d: flag %d, want checker %v", y, x, got, inDrain)
						}
					}
				}
				for y := 80; y < 96; y++ {
					for x := 32; x < 112; x++ {
						if got := res.flags[y][x]; got != 0 {
							t.Fatalf("rejected art row %d dot %d: flag %d", y, x, got)
						}
					}
				}
				// SFA2's LEVEL bar: every dot of the 5-row and 4-row
				// checkers flagged by the block test, middle rows
				// included, every dot of the 3-row checker by the strip
				// test, and none of the frame rows above. A solid dot
				// beside a checker whose opacity matches the checker's
				// phase completes a block and is flagged, as the 4-row
				// character's first bottom-row dot beside the 5-row
				// checker is, so the solid rows below are not checked.
				for y := 112; y < 120; y++ {
					for x := 32; x < 152; x++ {
						r, got := y-112, res.flags[y][x]
						checker := r >= 3 && (x < 80 || (x < 128 && r <= 6) || r <= 5)
						if checker && got == 0 {
							t.Fatalf("LEVEL bar row %d dot %d: checker dot not flagged", y, x)
						}
						if (r == 1 || r == 2) && got != 0 {
							t.Fatalf("LEVEL bar row %d dot %d: flag %d, want none", y, x, got)
						}
					}
				}
				// The 2-row strips: the one-color strip flagged, the
				// two-color one and the 4-dot one not.
				for y := 128; y < 136; y++ {
					for x := 32; x < 168; x++ {
						got := res.flags[y][x]
						want := (y == 130 || y == 131) && x < 80
						if (got != 0) != want {
							t.Fatalf("strip row %d dot %d: flag %d, want checker %v", y, x, got, want)
						}
					}
				}
				// The framed strip: every checker dot flagged, the holes
				// beside the frame column included, the frame not.
				for y := 144; y < 152; y++ {
					for x := 32; x < 64; x++ {
						got := res.flags[y][x]
						want := y >= 146 && y <= 148 && x >= 33 && x < 56
						if (got != 0) != want {
							t.Fatalf("framed strip row %d dot %d: flag %d, want checker %v", y, x, got, want)
						}
					}
				}
			})
		}
	}
}

// TestCheckerDetection2x2 holds detection to the rule on a screen of
// 16 by 16 characters whose sub-cells are checkers of differing phases
// and a solid cell, an arrangement no flip maps to itself, flipped four
// ways, so a seam read that takes the wrong sub-cell or ignores a flip
// flags differently.
func TestCheckerDetection2x2(t *testing.T) {
	rows := chkCharRows()
	subs := [4]int{chkP0, chkP0, chkP1, chkFull}
	const group = chkCharBase + 0x40
	type cell struct{ h, v bool }
	cells := map[[2]int]cell{
		{2, 2}: {}, {3, 2}: {h: true}, {2, 3}: {v: true}, {3, 3}: {h: true, v: true},
		{6, 2}: {}, {7, 2}: {}, {6, 3}: {}, {7, 3}: {},
	}
	op := func(sx, sy int) (bool, uint32) {
		sx, sy = sx&1023, sy&1023
		c, ok := cells[[2]int{sx >> 4, sy >> 4}]
		if !ok {
			return false, 1 << 11
		}
		dx, dy := sx&15, sy&15
		if c.h {
			dx = 15 - dx
		}
		if c.v {
			dy = 15 - dy
		}
		d := rows[subs[(dy/8)*2+dx/8]][dy&7][dx&7]
		return d != '0', 1<<11 | uint32(chkNibble(d))
	}
	maps := [4]uint32{0x20, 0x21, 0x22, 0x23}
	for shift := uint32(0); shift <= 2; shift++ {
		t.Run(fmt.Sprintf("shift %d", shift), func(t *testing.T) {
			v := benchVDP2()
			for i, ch := range append(subs[:], chkBlank, chkBlank, chkBlank, chkBlank) {
				base := uint32(group+i) * 0x20
				for y, row := range rows[ch] {
					for b := range 4 {
						v.WriteVRAM(base+uint32(y*4+b), chkNibble(row[2*b])<<4|chkNibble(row[2*b+1]))
					}
				}
			}
			for cy := range 64 {
				for cx := range 64 {
					c, ok := cells[[2]int{cx, cy}]
					msw, ch := uint16(1), uint16(group+4)
					if ok {
						ch = group
						if c.h {
							msw |= 0x4000
						}
						if c.v {
							msw |= 0x8000
						}
					}
					e := maps[cx/32+2*(cy/32)]*0x1000 + uint32(((cy%32)*32+cx%32)*4)
					v.WriteVRAM16(e, msw)
					v.WriteVRAM16(e+2, ch)
				}
			}
			chkNBG0(v, 0, 0)
			benchReg(v, vdp2CHCTLA, 0x0001)
			benchReg(v, vdp2MPABN0, uint16(maps[1]<<8|maps[0]))
			benchReg(v, vdp2MPCDN0, uint16(maps[3]<<8|maps[2]))
			res := chkRender(t, v, shift, true, 0)
			if pattern, holes := chkMatch(t, res, 0, op, func(x, y int) (int, int) { return x, y }); pattern == 0 || holes == 0 {
				t.Fatalf("%d pattern dots and %d holes flagged, want both", pattern, holes)
			}
		})
	}
}

// TestSetEnhanceForgetsCheckerLines holds the detection's previous
// lines to the renderer's opening: a line-scrolled row that steps one
// source row from the recorded line y-1 has detection on, and after
// setEnhance, as a renderer opening mid-frame does, the same row has no
// previous line, so its line scroll keeps detection off.
func TestSetEnhanceForgetsCheckerLines(t *testing.T) {
	v := benchVDP2()
	v.setEnhance(enhanceConfig{meshVDP2: true})
	var native lineRecord
	native.NSpans = 1
	native.Spans[0] = spanWord(entryNBGCell, 0)
	p := &native.NBG[0]
	p.IncXFP, p.IncYFP, p.LineIncXFP = 0x100, 0x100, 0x100
	p.LineScrollX, p.LineScrollXFP, p.BaseSyFP = true, 12<<8, 40<<8
	stale := checkerPrev{y: 5}
	stale.layers[0] = checkerOrigin{mapped: true, sx: 12, sy: 39}
	run := func() bool {
		first := native
		v.checkerRows(&first, &native, &v.enhance.checkPrev[0], 6)
		return first.NBG[0].Screen.Checker
	}
	v.enhance.checkPrev[0] = stale
	if !run() {
		t.Fatal("a row stepping one source row from the recorded previous line has detection off")
	}
	v.enhance.checkPrev[0] = stale
	v.setEnhance(enhanceConfig{meshVDP2: true})
	if run() {
		t.Fatal("after setEnhance a line-scrolled row took its previous line from before the reopening")
	}
}

// TestCheckerDetectionOff holds detection off for each row of the
// features scene where the row does not map source dots one to one or
// would not keep the source checker a screen checker, and holds a
// screen with the transparent code off to no flag.
func TestCheckerDetectionOff(t *testing.T) {
	cases := []struct {
		name  string
		setup func(v *VDP2)
		on    bool
	}{
		{"zoom", func(v *VDP2) { benchReg(v, vdp2ZMXIN0, 0); benchReg(v, vdp2ZMXDN0, 0x8000) }, false},
		{"vertical zoom", func(v *VDP2) { benchReg(v, vdp2ZMYIN0, 0); benchReg(v, vdp2ZMYDN0, 0x8000) }, false},
		{"mosaic", func(v *VDP2) { benchReg(v, vdp2MZCTL, 0x1101) }, false},
		{"line scroll of odd steps", func(v *VDP2) {
			chkLineScroll(v, func(l int) int { return l & 1 })
		}, false},
		{"vertical cell scroll of mixed parity", func(v *VDP2) {
			chkCellScroll(v, func(c int) int { return c & 1 })
		}, false},
		{"double-density interlace", func(v *VDP2) { benchRegOr(v, vdp2TVMD, 0x00C0) }, false},
		{"transparent code off", func(v *VDP2) { benchRegOr(v, vdp2BGON, 0x0100) }, true},
	}
	s := chkFeatures()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := benchVDP2()
			s.writeMap(v)
			chkNBG0(v, 0, 0)
			c.setup(v)
			res := chkRender(t, v, 1, true, 0)
			for y, row := range res.flags {
				if (row != nil) != c.on {
					t.Fatalf("row %d: detection on %v, want %v", y, row != nil, c.on)
				}
				if i := bytes.IndexAny(row, "\x01\x02"); i >= 0 {
					t.Fatalf("row %d dot %d flagged", y, i)
				}
			}
		})
	}
}

// chkLineScroll turns on NBG0's horizontal line scroll, one entry per
// line, line l's offset off(l) dots.
func chkLineScroll(v *VDP2, off func(l int) int) {
	benchRegOr(v, vdp2SCRCTL, 0x0002)
	benchReg(v, vdp2LSTA0U, 0x0000)
	benchReg(v, vdp2LSTA0L, 0xE000)
	for l := range 512 {
		v.WriteVRAM16(benchLineScroll+uint32(l)*4, uint16(off(l)&0x7FF))
		v.WriteVRAM16(benchLineScroll+uint32(l)*4+2, 0)
	}
}

// chkCellScroll turns on NBG0's vertical cell scroll, column c's offset
// off(c) dots.
func chkCellScroll(v *VDP2, off func(c int) int) {
	benchRegOr(v, vdp2SCRCTL, 0x0001)
	benchReg(v, vdp2VCSTAU, 0x0000)
	benchReg(v, vdp2VCSTAL, 0xEC00)
	for c := range 128 {
		v.WriteVRAM16(benchVCSTable+uint32(c)*4, uint16(off(c)&0x7FF))
		v.WriteVRAM16(benchVCSTable+uint32(c)*4+2, 0)
	}
}

// TestCheckerDetectionScrollKept holds detection on, and to the rule
// at each dot's own source dot, for line scroll whose offsets keep
// their parity and vertical cell scroll whose columns share a parity,
// from the second row: the first has no row above to compare with and
// reads a scroll table, so it is off.
func TestCheckerDetectionScrollKept(t *testing.T) {
	lineOff := func(l int) int { return 2 * (l % 5) }
	colOff := func(c int) int { return 2 * (c % 3) }
	cases := []struct {
		name  string
		setup func(v *VDP2)
		src   func(x, y int) (int, int)
	}{
		{"line scroll", func(v *VDP2) { chkLineScroll(v, lineOff) }, func(x, y int) (int, int) { return x + lineOff(y), y }},
		{"vertical cell scroll", func(v *VDP2) { chkCellScroll(v, colOff) }, func(x, y int) (int, int) { return x, y + colOff(x/8) }},
	}
	s := chkFeatures()
	for _, c := range cases {
		for shift := uint32(0); shift <= 2; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", c.name, shift), func(t *testing.T) {
				v := benchVDP2()
				s.writeMap(v)
				chkNBG0(v, 0, 0)
				c.setup(v)
				res := chkRender(t, v, shift, true, 0)
				if res.flags[0] != nil {
					t.Fatal("row 0: detection on")
				}
				if pattern, holes := chkMatch(t, res, 1, s.dot, c.src); pattern == 0 || holes == 0 {
					t.Fatalf("%d pattern dots and %d holes flagged, want both", pattern, holes)
				}
			})
		}
	}
}

// TestCheckerDetectionBitmap holds detection on a 512 by 256 NBG0
// bitmap, 16-color and 16.7M-color, to the rule with the bitmap
// wrapping on both axes, a checker block across its wrap corner: the
// column wraps to the width in every color mode (PDF Sec 4 Bit Map
// Size).
func TestCheckerDetectionBitmap(t *testing.T) {
	s := newChkScene()
	// The block's quarters sit at the bitmap's four corners, cells
	// taken around its 64 by 32 cells.
	for q := range 4 {
		cx, cy := (62+2*(q&1))&63, (30+(q&2))&31
		s.put(cx, cy, cx+2, cy+2, chkCell{ch: chkP0})
	}
	// Every opaque dot is one color: palette 0 color 0xB, or RGB red 0xB.
	op := func(x, y int) (bool, uint32) {
		o, _ := s.dot(x&511, y&255)
		return o, 0xB
	}
	write16 := func(v *VDP2) {
		const base = 3 * 0x20000
		for y := range 256 {
			for x := 0; x < 512; x += 2 {
				var b byte
				if o, _ := op(x, y); o {
					b |= 0xB0
				}
				if o, _ := op(x+1, y); o {
					b |= 0x0B
				}
				v.WriteVRAM(base+uint32(y*256+x/2), b)
			}
		}
	}
	write32 := func(v *VDP2) {
		for y := range 256 {
			for x := range 512 {
				var w0, w1 uint16
				if o, _ := op(x, y); o {
					w0, w1 = 0x8000, 0x000B
				}
				a := uint32(y*512+x) * 4
				v.WriteVRAM16(a, w0)
				v.WriteVRAM16(a+2, w1)
			}
		}
	}
	modes := []struct {
		name   string
		chctla uint16
		mpofn  uint16
		write  func(v *VDP2)
	}{
		{"16-color", 0x0002, 0x0003, write16},
		{"16.7M-color", 0x0042, 0x0000, write32},
	}
	for _, m := range modes {
		for shift := uint32(0); shift <= 2; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", m.name, shift), func(t *testing.T) {
				v := benchVDP2()
				m.write(v)
				benchRegOr(v, vdp2BGON, 0x0001)
				benchReg(v, vdp2CHCTLA, m.chctla)
				benchReg(v, vdp2BMPNA, 0x0000)
				benchReg(v, vdp2MPOFN, m.mpofn)
				benchRegOr(v, vdp2PRINA, 7)
				sx, sy := 512-160, 256-112
				benchReg(v, vdp2SCXIN0, uint16(sx))
				benchReg(v, vdp2SCYIN0, uint16(sy))
				res := chkRender(t, v, shift, true, 0)
				if pattern, holes := chkMatch(t, res, 0, op, func(x, y int) (int, int) { return x + sx, y + sy }); pattern == 0 || holes == 0 {
					t.Fatalf("%d pattern dots and %d holes flagged, want both", pattern, holes)
				}
			})
		}
	}
}

// TestCheckerDetectionBitmapCellScrollOff holds detection off on every
// row of a 16-color NBG0 bitmap with vertical cell scroll, even with
// every column's offset 0: bitmap detection reads one bitmap row for
// the whole row, which the per-column offsets do not keep.
func TestCheckerDetectionBitmapCellScrollOff(t *testing.T) {
	s := newChkScene()
	s.put(62, 30, 64, 32, chkCell{ch: chkP0})
	const base = 3 * 0x20000
	v := benchVDP2()
	for y := range 256 {
		for x := 0; x < 512; x += 2 {
			var b byte
			if o, _ := s.dot(x, y); o {
				b |= 0xB0
			}
			if o, _ := s.dot(x+1, y); o {
				b |= 0x0B
			}
			v.WriteVRAM(base+uint32(y*256+x/2), b)
		}
	}
	benchRegOr(v, vdp2BGON, 0x0001)
	benchReg(v, vdp2CHCTLA, 0x0002)
	benchReg(v, vdp2BMPNA, 0x0000)
	benchReg(v, vdp2MPOFN, 0x0003)
	benchRegOr(v, vdp2PRINA, 7)
	chkCellScroll(v, func(int) int { return 0 })
	res := chkRender(t, v, 1, true, 0)
	for y, row := range res.flags {
		if row != nil {
			t.Fatalf("row %d: detection on, want off", y)
		}
	}
}

// chkRBG0 enables RBG0 as a 16-color 1x1 cell screen of 2-word pattern
// names, every plane plane A of the scene, rotation parameter A at
// benchRotTable with the identity matrix and the start point (xst,
// yst), and screen-over mode over.
func chkRBG0(v *VDP2, xst, yst int, over uint16) {
	benchRegOr(v, vdp2BGON, 0x0010)
	benchReg(v, vdp2PRIR, 7)
	benchReg(v, vdp2RPMD, 0x0000)
	benchReg(v, vdp2RPRCTL, 0x0000)
	benchReg(v, vdp2KTCTL, 0x0000)
	benchReg(v, vdp2RPTAU, 0x0000)
	benchReg(v, vdp2RPTAL, 0xA000)
	benchReg(v, vdp2PNCR, 0x0000)
	benchReg(v, vdp2MPOFR, 0x0000)
	benchReg(v, vdp2PLSZ, over<<10)
	for i := range 8 {
		benchReg(v, vdp2MPABRA+i, uint16(chkMaps[0]<<8|chkMaps[0]))
	}
	one, zero := benchFixed{0x0001, 0x0000}, benchFixed{}
	benchRotation(v, benchRotTable, one, zero, zero, one, uint16(xst&0x1FFF), uint16(yst&0x1FFF))
}

// TestCheckerDetectionRBG holds RBG0 detection to the rule over its
// map under the identity rotation, wrapped across the plane seams and
// transparent past the map under screen-over mode 2, and holds it off
// for a rotation and for a coefficient table.
func TestCheckerDetectionRBG(t *testing.T) {
	s := newChkScene()
	s.put(62, 2, 64, 6, chkCell{ch: chkP0})
	s.put(0, 2, 2, 6, chkCell{ch: chkP0, pal: 2})
	wrap := func(x, y int) (bool, uint32) { return s.dot(x&511, y&511) }
	past := func(x, y int) (bool, uint32) {
		if x < 0 || x >= 2048 || y < 0 || y >= 2048 {
			return false, 0
		}
		return wrap(x, y)
	}
	cases := []struct {
		name     string
		xst, yst int
		over     uint16
		extra    func(v *VDP2)
		op       chkAt
	}{
		{"plane seams", 512 - 160, 0, 0, nil, wrap},
		{"screen-over transparent", -8, 0, 2, nil, past},
		{"rotation", 0, 0, 0, func(v *VDP2) { benchRotation30(v, benchRotTable) }, nil},
		{"coefficient table", 0, 0, 0, benchRBG0Coefficients, nil},
	}
	for _, c := range cases {
		for shift := uint32(0); shift <= 2; shift++ {
			t.Run(fmt.Sprintf("%s shift %d", c.name, shift), func(t *testing.T) {
				v := benchVDP2()
				s.writeMap(v)
				chkRBG0(v, c.xst, c.yst, c.over)
				if c.extra != nil {
					c.extra(v)
				}
				res := chkRender(t, v, shift, true, 4)
				if c.op == nil {
					for y, row := range res.flags {
						if row != nil {
							t.Fatalf("row %d: detection on", y)
						}
					}
					return
				}
				if pattern, holes := chkMatch(t, res, 0, c.op, func(x, y int) (int, int) { return x + c.xst, y + c.yst }); pattern == 0 || holes == 0 {
					t.Fatalf("%d pattern dots and %d holes flagged, want both", pattern, holes)
				}
			})
		}
	}
}

// TestCheckerFrameAveragesComplement holds the frame with mesh
// transparency on to the mean of the frame drawn with the checkered
// NBG0 as it is and with its complement, at scale shifts 0 to 2, NBG3
// below it showing through. The complement is the scene with each
// checker cell's character of the other phase, which is the builder's
// output when every pattern dot shares a color: the holes take that
// color and the pattern dots clear. The test first holds the flags to
// exactly the checker rows of the checker cells, which the complement
// assumes.
func TestCheckerFrameAveragesComplement(t *testing.T) {
	build := func(inv bool) *chkScene {
		s := newChkScene()
		drain, low, p0, p1 := chkDrain, chkDrainLow, chkP0, chkP1
		if inv {
			drain, low, p0, p1 = chkDrainInv, chkDrainLowInv, chkP1, chkP0
		}
		s.put(4, 2, 14, 3, chkCell{ch: drain})
		s.put(4, 3, 14, 4, chkCell{ch: low})
		s.put(14, 2, 18, 3, chkCell{ch: chkFull})
		s.put(14, 3, 18, 4, chkCell{ch: chkFullLow})
		s.put(20, 6, 21, 8, chkCell{ch: p0})
		s.put(21, 6, 22, 8, chkCell{ch: p1, h: true})
		return s
	}
	checkerRow := func(s *chkScene, x, y int) bool {
		c := s.cells[[2]int{x >> 3, y >> 3}]
		row := s.chars[c.ch][y&7]
		return strings.Contains(row, "0") && strings.Trim(row, "0") != ""
	}
	for shift := uint32(0); shift <= 2; shift++ {
		t.Run(fmt.Sprintf("shift %d", shift), func(t *testing.T) {
			render := func(s *chkScene, mesh bool) chkResult {
				v := benchVDP2()
				benchNBG3Cell4(v, 3)
				s.writeMap(v)
				chkNBG0(v, 0, 0)
				return chkRender(t, v, shift, mesh, 0)
			}
			orig := build(false)
			got := render(orig, true)
			for y, row := range got.flags {
				for x, f := range row {
					if (f != 0) != checkerRow(orig, x, y) {
						t.Fatalf("row %d dot %d: flag %d, want checker %v", y, x, f, checkerRow(orig, x, y))
					}
				}
			}
			a := render(orig, false).frame
			b := render(build(true), false).frame
			if bytes.Equal(a, b) {
				t.Fatal("the scene and its complement draw the same frame")
			}
			for i := range a {
				if want := byte((uint32(a[i]) + uint32(b[i])) / 2); got.frame[i] != want {
					t.Fatalf("byte %d (pixel %d) = %#02x, want the mean of %#02x and %#02x", i, i/4, got.frame[i], a[i], b[i])
				}
			}
		})
	}
}

// chkScenes are the checker scenes as VDP2 scenes for the renderer
// comparisons: the features scene at each scroll, with kept line and
// vertical cell scroll, NBG3 below, and NBG1 checkered under it, and
// RBG0 across its plane seams and past its map.
func chkScenes() []benchVDP2Scene {
	nbg := func(name string, sx, sy int, extra func(v *VDP2)) benchVDP2Scene {
		return benchVDP2Scene{name: name, build: func() (*VDP2, vdp1FBView) {
			v := benchVDP2()
			chkFeatures().writeMap(v)
			chkNBG0(v, sx, sy)
			if extra != nil {
				extra(v)
			}
			return v, vdp1FBView{}
		}}
	}
	rbg := func(name string, xst int, over uint16) benchVDP2Scene {
		return benchVDP2Scene{name: name, build: func() (*VDP2, vdp1FBView) {
			v := benchVDP2()
			s := newChkScene()
			s.put(62, 2, 64, 6, chkCell{ch: chkP0})
			s.put(0, 2, 2, 6, chkCell{ch: chkP0, pal: 2})
			s.writeMap(v)
			chkRBG0(v, xst, 0, over)
			return v, vdp1FBView{}
		}}
	}
	return []benchVDP2Scene{
		nbg("checker origin", 0, 0, nil),
		nbg("checker odd scroll", 3, 5, nil),
		nbg("checker plane corner", 512-160, 512-112, nil),
		nbg("checker map wrap", 1024-160, 1024-112, nil),
		nbg("checker line scroll", 0, 0, func(v *VDP2) { chkLineScroll(v, func(l int) int { return 2 * (l % 5) }) }),
		nbg("checker vertical cell scroll", 0, 0, func(v *VDP2) { chkCellScroll(v, func(c int) int { return 2 * (c % 3) }) }),
		nbg("checker over NBG3", 0, 0, func(v *VDP2) { benchNBG3Cell4(v, 3) }),
		nbg("checker over checkered NBG1", 0, 0, func(v *VDP2) {
			benchRegOr(v, vdp2BGON, 0x0002)
			benchReg(v, vdp2MPABN1, uint16(chkMaps[1]<<8|chkMaps[0]))
			benchReg(v, vdp2MPCDN1, uint16(chkMaps[3]<<8|chkMaps[2]))
			benchRegOr(v, vdp2PRINA, 6<<8)
			benchReg(v, vdp2SCXIN1, 1)
		}),
		rbg("checker RBG0 plane seams", 512-160, 0),
		rbg("checker RBG0 screen-over transparent", -8, 2),
	}
}

// TestExecEnhancedGPUCheckerMatchesSoftware runs the enhanced GPU
// renderer with mesh transparency on the exec device against the
// enhanced software renderer over the checker scenes and the
// equivalenceFrames, at scale shifts 0 to 2 and batch rows of 1 and the
// renderer's own: detection in the spans' segments, the row flags, the
// builder, and the second composite of checker slots.
func TestExecEnhancedGPUCheckerMatchesSoftware(t *testing.T) {
	parent, subs := ComputeSources()
	for shift := uint32(0); shift <= 2; shift++ {
		for _, rows := range []int{1, gpuBatchLines >> shift} {
			for _, s := range chkScenes() {
				t.Run(fmt.Sprintf("%s shift %d batch %d", s.name, shift, rows), func(t *testing.T) {
					cfg := enhanceConfig{shift: shift, meshVDP1: true, meshVDP2: true}
					dev := &execDevice{}
					gpuMatchesSoftware(t, s, func(v *VDP2, v1 *VDP1) (*enhancedGPURenderer, error) {
						prog, err := hostgpu.Build(dev, nil, parent, subs...)
						if err != nil {
							return nil, err
						}
						v.setEnhance(cfg)
						return newEnhancedGPURenderer(v, v1, prog, rows)
					}, func(v *VDP2) frameRenderer {
						v.setEnhance(cfg)
						return newEnhancedRenderer(v, NewVDP1(NewSCU()))
					})
					if dev.runs["BuildSideSpan"] == 0 || dev.runs["CompositeSideSpan"] == 0 {
						t.Fatalf("builder dispatches %d, second composite dispatches %d, want both", dev.runs["BuildSideSpan"], dev.runs["CompositeSideSpan"])
					}
				})
			}
		}
	}
}

// BenchmarkCheckerComposite renders a frame through the enhanced
// software renderer at scale shift 1 with mesh transparency off and on:
// the six-layer scene, whose four normal scroll screens map one to one
// and hold no checker, so detection runs on every dot of them and flags
// none; the features scene, checkers the size of a HUD; and a
// full-screen checker layer, where every row runs the builder and the
// second composite.
func BenchmarkCheckerComposite(b *testing.B) {
	full := func() (*VDP2, vdp1FBView) {
		v := benchVDP2()
		s := newChkScene()
		s.put(0, 0, 128, 128, chkCell{ch: chkP0})
		s.writeMap(v)
		chkNBG0(v, 0, 0)
		benchNBG3Cell4(v, 3)
		return v, vdp1FBView{}
	}
	features := func() (*VDP2, vdp1FBView) {
		v := benchVDP2()
		chkFeatures().writeMap(v)
		chkNBG0(v, 0, 0)
		benchNBG3Cell4(v, 3)
		return v, vdp1FBView{}
	}
	scenes := []benchVDP2Scene{
		{name: "six layers", build: benchSixLayers},
		{name: "HUD checker", build: features},
		{name: "full-screen checker", build: full},
	}
	for _, s := range scenes {
		for _, on := range []bool{false, true} {
			b.Run(fmt.Sprintf("%s on %v", s.name, on), func(b *testing.B) {
				v, fb := s.build()
				v.setEnhance(enhanceConfig{shift: 1, meshVDP1: on, meshVDP2: on})
				v1 := NewVDP1(NewSCU())
				if fb.data != nil {
					copy(v1.DisplayFB(), fb.data)
					fb.data = v1.DisplayFB()
				}
				e := newEnhancedRenderer(v, v1)
				defer e.close()
				renderFrame(v, e, fb, nil)
				renderFrame(v, e, fb, nil)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					renderFrame(v, e, fb, nil)
				}
			})
		}
	}
}

// chkRect is an inclusive rectangle of native dots.
type chkRect struct{ x0, y0, x1, y1 int }

// chkNeighborMean holds each dot (x, y) of the rectangles, with x+1
// inside the same rectangle, in frame got to the mean of the accurate
// frame ref at (x, y) and (x+1, y): where the mesh, the checkers, and
// what is behind them are uniform with a period of two dots, the
// second composite is the hardware's picture at the neighbor dot, so
// mesh transparency shows the mean of two neighboring hardware dots.
// It also holds some checked dot's two hardware dots apart.
func chkNeighborMean(t *testing.T, got, ref []byte, stride int, rects []chkRect) {
	t.Helper()
	apart := false
	for _, r := range rects {
		for y := r.y0; y <= r.y1; y++ {
			for x := r.x0; x < r.x1; x++ {
				for c := range 3 {
					i := y*stride + x*4 + c
					a, b := ref[i], ref[i+4]
					apart = apart || a != b
					if want := byte((uint32(a) + uint32(b)) / 2); got[i] != want {
						t.Fatalf("dot (%d, %d) channel %d = %#02x, want the mean of %#02x and %#02x", x, y, c, got[i], a, b)
					}
				}
			}
		}
	}
	if !apart {
		t.Fatal("no checked dot differs from its neighbor in the hardware frame")
	}
}

// TestCheckerWithVDP1Mesh draws a VDP1 mesh polygon over an NBG0
// checker, at both relative parities of the mesh and the checker and
// with NBG0 above and below the sprites, and holds the frame with mesh
// transparency on to the mean of neighboring hardware dots
// (chkNeighborMean) where the two overlap, where only the checker
// shows, and where only the mesh shows.
func TestCheckerWithVDP1Mesh(t *testing.T) {
	for _, pri := range []uint16{7, 5} {
		for sx := range 2 {
			t.Run(fmt.Sprintf("NBG0 priority %d scroll %d", pri, sx), func(t *testing.T) {
				ref, stride, _ := chkMeshRender(t, enhanceConfig{}, pri, sx)
				got, _, _ := chkMeshRender(t, enhanceConfig{meshVDP1: true, meshVDP2: true}, pri, sx)
				// Each area on its own, so each must show differing
				// hardware dots.
				for _, r := range chkMeshRects {
					chkNeighborMean(t, got, ref, stride, []chkRect{r})
				}
			})
		}
	}
}

// chkMeshRects are the areas of chkMeshRender's frame where the mesh
// and the checker overlap, where only the checker shows, and where only
// the mesh shows. The checker-only strip starts right of the drive's
// CPU frame buffer writes at dots 3 and 20 (vdp1DriveLine).
var chkMeshRects = []chkRect{
	{44, 44, 243, 115},
	{24, 20, 35, 163},
	{252, 44, 275, 115},
}

// chkMeshRender draws a VDP1 mesh polygon over an NBG0 checker at
// priority pri, scrolled sx, through the enhanced software renderer at
// configuration cfg, and returns the frame, its stride, and whether
// the mesh activated the doubled pair.
func chkMeshRender(t *testing.T, cfg enhanceConfig, pri uint16, sx int) ([]byte, int, bool) {
	t.Helper()
	v1, l := benchVDP1()
	l.add(benchCmd{ctrl: 0x0004, pmod: 0x0100, colr: 0xFC00, xa: 40, ya: 40, xb: 280, yb: 40, xc: 280, yc: 120, xd: 40, yd: 120})
	l.end()
	s := newChkScene()
	s.put(2, 2, 31, 21, chkCell{ch: chkP0})
	v2 := spriteVDP2()
	// SPCLMD: a sprite dot with its MSB set is RGB, so the blue mesh
	// shows at priority register 0's 6.
	benchReg(v2, vdp2SPCTL, 0x0020)
	s.writeMap(v2)
	chkNBG0(v2, sx, 0)
	benchReg(v2, vdp2PRINA, pri)
	v2.setEnhance(cfg)
	e := newEnhancedRenderer(v2, v1)
	defer e.close()
	d := &vdp1FrameDrive{v1: v1, v2: v2, g: e}
	d.frames(t)
	d.change()
	e.vdp1Line(1)
	renderFrame(v2, e, v2.vdp1View(v1), nil)
	stride := e.framebufferStride()
	return bytes.Clone(e.framebuffer()[:stride*e.displayHeight()]), stride, v2.enhance.meshActive
}

// TestMeshPartsSeparate holds each part of mesh transparency to its own
// side. With only the VDP1 part on, a VDP1 mesh over an NBG0 checker
// activates the doubled pair and blends where the mesh shows alone,
// while the checker turns no detection on and draws as with the option
// off where it shows alone. With only the VDP2 part on, the mesh does
// not activate and draws as with the option off where it shows alone,
// while the checker blends where it shows alone.
func TestMeshPartsSeparate(t *testing.T) {
	ref, stride, _ := chkMeshRender(t, enhanceConfig{}, 7, 0)
	meshOnly, checkerOnly := []chkRect{chkMeshRects[2]}, []chkRect{chkMeshRects[1]}
	same := func(t *testing.T, got []byte, rects []chkRect) {
		t.Helper()
		for _, r := range rects {
			for y := r.y0; y <= r.y1; y++ {
				a, b := y*stride+r.x0*4, y*stride+(r.x1+1)*4
				if !bytes.Equal(got[a:b], ref[a:b]) {
					t.Fatalf("row %d of %+v differs from the frame with the option off", y, r)
				}
			}
		}
	}
	t.Run("VDP1 part", func(t *testing.T) {
		got, _, active := chkMeshRender(t, enhanceConfig{meshVDP1: true}, 7, 0)
		if !active {
			t.Fatal("the mesh did not activate the doubled pair")
		}
		chkNeighborMean(t, got, ref, stride, meshOnly)
		same(t, got, checkerOnly)
		v := benchVDP2()
		chkFeatures().writeMap(v)
		chkNBG0(v, 0, 0)
		for y, row := range chkRenderConfig(t, v, enhanceConfig{meshVDP1: true}, 0).flags {
			if row != nil {
				t.Fatalf("row %d: detection on", y)
			}
		}
	})
	t.Run("VDP2 part", func(t *testing.T) {
		got, _, active := chkMeshRender(t, enhanceConfig{meshVDP2: true}, 7, 0)
		if active {
			t.Fatal("the mesh activated the doubled pair")
		}
		chkNeighborMean(t, got, ref, stride, checkerOnly)
		same(t, got, meshOnly)
	})
}

// TestCheckerTwoLayers holds two checkered layers, NBG0 over NBG1 in
// other colors, at both relative parities, to the mean of neighboring
// hardware dots (chkNeighborMean) where the two overlap and where each
// shows alone.
func TestCheckerTwoLayers(t *testing.T) {
	s := newChkScene()
	s.put(2, 2, 20, 12, chkCell{ch: chkP0})
	s.put(12, 6, 30, 18, chkCell{ch: chkP0, pal: 2})
	rects := []chkRect{
		{100, 52, 155, 91},
		{20, 20, 91, 43},
		{164, 100, 235, 139},
	}
	for sx := range 2 {
		t.Run(fmt.Sprintf("NBG1 scroll %d", sx), func(t *testing.T) {
			render := func(mesh bool) chkResult {
				v := benchVDP2()
				for i := uint32(256); i < 512; i++ {
					benchCRAM(v, i, uint16((i*0x1357+0x0842)&0x7FFF))
				}
				s.writeMap(v)
				chkNBG0(v, 0, 0)
				benchRegOr(v, vdp2BGON, 0x0002)
				benchReg(v, vdp2MPABN1, uint16(chkMaps[1]<<8|chkMaps[0]))
				benchReg(v, vdp2MPCDN1, uint16(chkMaps[3]<<8|chkMaps[2]))
				benchRegOr(v, vdp2PRINA, 6<<8)
				benchReg(v, vdp2CRAOFA, 0x0010)
				benchReg(v, vdp2SCXIN1, uint16(sx))
				return chkRender(t, v, 0, mesh, 1)
			}
			ref := render(false).frame
			got := render(true).frame
			chkNeighborMean(t, got, ref, len(ref)/224, rects)
		})
	}
}
