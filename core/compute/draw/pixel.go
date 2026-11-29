// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package draw

// The pixel write's passes. The walk stores every dot as it draws
// it (PassStore). A device draws a batch of ops in two passes over
// the same dots with no order between its threads: the tag pass
// (PassTag) raises each dot's pixel key word to the dot's draw order
// key, so the word ends at the key of the batch's last dot on the
// pixel, and the write pass (PassWrite) stores only the dot whose
// key the word holds. The two passes give the pixel the batch's last
// replace-class dot, which is the walk's result on a pixel whose
// dots replace.
const (
	PassStore = 0
	PassTag   = 1
	PassWrite = 2
)

// PixelParams is the per-command state of the pixel write: the color
// calculation mode and draw mode bits, the clip rectangles, the
// frame buffer geometry, the pass, and the route. The caller resolves
// the frame buffer to draw into (under DIE=1 with DIL=1 the odd-field
// buffer) and, for 8-bit frame buffers and MSB-on, sets CC to 0 since
// those modes replace. The walk's ops run the store pass with route 0,
// and generate sets both for the ops a device or an enhanced renderer
// draws.
type PixelParams struct {
	CC         uint32 // CMDPMOD bits 2:0: 0 replace, 1 shadow, 2 half luminance, 3 half transparent, 4-7 with Gouraud
	MSBOn      uint32 // CMDPMOD MON, 1 to set the pixel MSB: a bit the pixel write shifts into place
	Mesh       uint32 // CMDPMOD MESH, 1 to draw only where x+y is even: a bit Admits masks with
	UserClip   uint32 // CMDPMOD bits 10:9: 2 draws inside the user clip only, 3 outside only
	UCX1       int32  // user clip rectangle, exclusive bounds: mode 2 draws strictly inside, mode 3 strictly outside (the walk widens its rectangle by one)
	UCY1       int32
	UCX2       int32
	UCY2       int32
	ClipX      int32 // system clip, inclusive, clamped to the frame buffer
	ClipY      int32
	DIE        uint32 // 1 for double interlace, y spanning both fields with DIL selecting the parity drawn: a bit Admits masks with
	DILOdd     uint32 // 1 for the odd parity under DIE: a bit Admits compares
	Is8bpp     bool
	FBWidth    int32
	FBHeight   int32  // rows of the frame buffer the op draws into
	ScaleShift uint32 // log2 of the render scale N (N = 1 << ScaleShift), 0 at native: positions are in scaled dots, and the parities and the DIE row are taken on the native dot
	Pass       uint32 // PassStore, PassTag, or PassWrite
	Side       uint32 // 1 for an op drawn with side samples (mesh transparency), whose frame buffer holds them in its upper half
	SideMesh   uint32 // 1 for an op drawn with side samples that is a mesh, whose Mesh is then clear (putDotSide)
	Wide       uint32 // 1 for a color calculation op drawn with expanded color, which keeps 8-bit colors beside its pixels (wide.go)
	Route      uint32 // nonzero when a dot cannot take the plain store (pixelRoute)
}

// pixelRoute is the route of an op's dots, set once per op: nonzero
// when a dot cannot take the plain store of the store pass, which is
// in a keyed pass, for an op drawn with side samples, and for a wide
// op, whose store also writes its 8-bit color. Each enhancement that
// needs per-dot handling adds its condition here.
func pixelRoute(p *PixelParams) uint32 {
	if p.Pass != PassStore || p.Side != 0 || p.Wide != 0 {
		return 1
	}
	return 0
}

// DotValues are the per-dot values the enhancements add to a dot, past
// its pixel and Gouraud value, passed to the pixel write by pointer so
// a later enhancement adds its fields here instead of changing the
// span and store signatures. A span keeps one and sets its fields only
// for an op that uses them. GouraudWide is expanded color's 8-bit
// Gouraud value, packed as a decoded color.
type DotValues struct {
	GouraudWide uint32
}

// YieldChunk is the dots a span function draws between checks of its
// cycle budget: it returns at the first chunk boundary at or past the
// budget. Smaller values give finer SH-2 / VDP1 interleaving at the
// cost of more in-loop branch overhead; larger values reduce overhead
// but allow more system cycles of overshoot per yield. Must be at
// least 1.
const YieldChunk = 8

// UnboundedCycles is a budget no line reaches.
const UnboundedCycles = 0x7FFFFFFF

// Admits is the pixel write's gate: whether a dot at (x, y), in the
// command's coordinates (logical rows under DIE), lands. It lands
// inside the system clip, inside the user clip in user clip mode 2
// and outside it in mode 3 (userClipAdmits), where x+y is even under
// mesh, and on the drawn field's parity under double interlace. The
// mesh and the parity are taken on the native dot, the position
// shifted right by ScaleShift, so a sub-dot takes its block's
// decision. An op drawn with side samples has Mesh clear, so a mesh
// draws every dot there (PixelParams.SideMesh). The answer depends on the
// position and the params alone, so a pixel's dots all share it. The
// checks are written to inline into the per-dot store: the clip
// compares unsigned, so a negative coordinate fails as a large one
// (the clip bounds are never negative); mesh and the parity are
// masks, Mesh, DIE, and DILOdd being 0 or 1.
func Admits(p *PixelParams, x, y int32) bool {
	return uint32(x) <= uint32(p.ClipX) && uint32(y) <= uint32(p.ClipY) &&
		(p.UserClip < 2 || userClipAdmits(p, x, y)) &&
		(p.Mesh&(uint32(x^y)>>p.ScaleShift)|p.DIE&(uint32(y)>>p.ScaleShift^p.DILOdd))&1 == 0
}

// userClipAdmits is the user clip's part of the gate: whether the
// dot is strictly inside the bounds, which mode 2 admits and mode 3
// rejects.
func userClipAdmits(p *PixelParams, x, y int32) bool {
	return (x > p.UCX1 && x < p.UCX2 && y > p.UCY1 && y < p.UCY2) == (p.UserClip == 2)
}

// ReadsDestination reports whether the combine reads the pixel
// already in the frame buffer: shadow and half transparency, the odd
// color calculation modes.
func ReadsDestination(p *PixelParams) bool {
	return p.CC&1 != 0
}

// NoStore is the combine's result when the dot stores nothing: a
// value above any 16-bit pixel.
const NoStore = 1 << 16

// halfLuminance halves each channel of the pixel, the MSB kept: the
// source pixel in color calculation modes 2 and 6, and the destination
// pixel under shadow, modes 1 and 5.
func halfLuminance(pixel uint32) uint32 {
	sr := (pixel & 0x1F) >> 1
	sg := ((pixel >> 5) & 0x1F) >> 1
	sb := ((pixel >> 10) & 0x1F) >> 1
	return (pixel & 0x8000) | sb<<10 | sg<<5 | sr
}

// ApplyColorCalc applies a color calculation mode other than replace
// to a source pixel against the destination pixel dst, returning the
// value to store or NoStore. Shadow (modes 1 and 5) halves the
// destination where its MSB is set and stores nothing otherwise, the
// source and Gouraud unused. The other modes apply the Gouraud
// correction for modes 4 to 7, then half luminance or half
// transparency. It is one call for the non-replace modes, so that
// Combine inlines into the per-dot store. The distorted sprite's line
// writes the Gouraud correction in place too (texturedLineSpan), and
// TestDistortedDirectStoreMatchesPutDot holds the two equal.
func ApplyColorCalc(cc, dst, pixel, gouraud uint32) uint32 {
	if cc&3 == 1 {
		if dst&0x8000 == 0 {
			return NoStore
		}
		return halfLuminance(dst)
	}
	if cc >= 4 {
		sr := int32(pixel&0x1F) + int32(gouraud&0x1F) - 0x10
		sg := int32((pixel>>5)&0x1F) + int32((gouraud>>5)&0x1F) - 0x10
		sb := int32((pixel>>10)&0x1F) + int32((gouraud>>10)&0x1F) - 0x10
		pixel = (pixel & 0x8000) | clamp5(sb)<<10 | clamp5(sg)<<5 | clamp5(sr)
	}
	switch cc & 3 {
	case 2:
		return halfLuminance(pixel)
	case 3:
		if dst&0x8000 == 0 {
			return pixel
		}
		sr := ((pixel & 0x1F) + (dst & 0x1F)) >> 1
		sg := (((pixel >> 5) & 0x1F) + ((dst >> 5) & 0x1F)) >> 1
		sb := (((pixel >> 10) & 0x1F) + ((dst >> 10) & 0x1F)) >> 1
		return (pixel & 0x8000) | sb<<10 | sg<<5 | sr
	}
	return pixel
}

// Combine is the pixel write's value rule: from the destination
// pixel dst (meaningful only when ReadsDestination), the source
// pixel, and the Gouraud value, the value to store, or NoStore.
// Replace stores the source with bit 15 set under MSB-on (MSBOn is
// 0 or 1; the walk forces replace mode for MSB-on); the other modes
// go through ApplyColorCalc. An 8-bit frame buffer's store keeps
// the low byte: the walk forces replace mode there, so the width is
// the store's, not the rule's.
func Combine(p *PixelParams, dst, pixel, gouraud uint32) uint32 {
	if p.CC != 0 {
		return ApplyColorCalc(p.CC, dst, pixel, gouraud)
	}
	return pixel | p.MSBOn<<15
}

// unshadedValue is the value of an unshaded direct store
// (unshadedWrite), from the color calculation mode cc, 0 or 2, and the
// MSB-on bit msbOn (0 or 1): the value Combine gives with no
// destination, the pixel with bit 15 set under MSB-on for replace and
// its half luminance for mode 2. MSB-on arrives only with replace
// (pixelParams), and Combine ignores it for mode 2, as this does. Its
// only call is halfLuminance, small enough that a per-dot loop
// computing the value is not slowed by it.
func unshadedValue(cc, msbOn, pixel uint32) uint32 {
	if cc == 0 {
		return pixel | msbOn<<15
	}
	return halfLuminance(pixel)
}

// simpleStore is a direct store's write (SimpleWrite): the value as a
// 16-bit word at (x, y) of b's frame buffer when the dot is inside the
// system clip (clipX, clipY), in a frame buffer fbw pixels wide. It is
// the decision PutDot reaches for a dot under SimpleWrite: the gate is
// the system clip alone and the physical row is y.
func simpleStore(b *Buffers, x, y, clipX, clipY, fbw int32, value uint32) {
	if x >= 0 && x <= clipX && y >= 0 && y <= clipY {
		b.FB.PutU16BE(uint32(y*fbw+x)*2, uint16(value))
	}
}

// PutDot writes the dot at (x, y) into b's frame buffer: Admits
// decides whether it lands, the physical row is y halved under DIE,
// and then the op's route decides what the dot does, one test per dot.
// With route 0 the dot takes the plain store: the destination read
// when the mode reads it, Combine for the value, and a byte store in
// an 8-bit frame buffer and a word store otherwise, reading neither
// the key nor the round state. Any other route goes through
// putDotKeyed with the dot's draw order key (LineKey) and its values
// dv. The plain store is the store primitive's (storeDot) plain part,
// kept inline, since it is the walk's per-dot store.
//
// Under DIE=1 the game submits y in 0..2*height-1 (VDP1 manual Table
// 1.2): the DIL parity filter discards the opposite parity and the
// surviving y halves to the physical row.
func PutDot(b *Buffers, p *PixelParams, x, y int32, pixel, gouraud, key uint32, dv *DotValues) {
	if p.Route != 0 {
		putDotKeyed(b, p, x, y, pixel, gouraud, key, dv)
		return
	}
	if !Admits(p, x, y) {
		return
	}
	index := uint32(PhysicalRow(p, y)*p.FBWidth + x)
	dst := uint32(0)
	if ReadsDestination(p) {
		dst = uint32(b.FB.U16BE(index * 2))
	}
	out := Combine(p, dst, pixel, gouraud)
	if out == NoStore {
		return
	}
	if p.Is8bpp {
		b.FB.PutU8(index, uint8(out))
		return
	}
	b.FB.PutU16BE(index*2, uint16(out))
}

// putDotKeyed is the pixel write of a dot whose route is not the plain
// store, in every pass: Admits and the physical index as in PutDot. A
// dot of an op drawn with side samples goes to putDotSide. In the
// store pass the dot is stored through the store primitive (storeDot),
// reading no round state. In the tag and write passes a dot that reads
// the destination is appended to its pixel's fragment list in the tag
// pass, for the round's resolve to apply in order, and is nothing in
// the write pass. For a replace-class dot the tag pass raises the
// pixel's order stamp to the dot's key, and the write pass stores the
// dot through the store primitive when the stamp holds its key.
func putDotKeyed(b *Buffers, p *PixelParams, x, y int32, pixel, gouraud, key uint32, dv *DotValues) {
	if p.Side != 0 {
		putDotSide(b, p, x, y, pixel, gouraud, key, dv)
		return
	}
	if !Admits(p, x, y) {
		return
	}
	index := uint32(PhysicalRow(p, y)*p.FBWidth + x)
	if p.Pass != PassStore {
		if ReadsDestination(p) {
			if p.Pass == PassTag {
				appendFragment(b, p, index, key, pixel, gouraud, dv)
			}
			return
		}
		if p.Pass == PassTag {
			b.Round.Stamps.Raise(index, key)
			return
		}
		if b.Round.Stamps[index] != key {
			return
		}
	}
	storeDot(b, p, index, 0, pixel, gouraud, dv)
}

// storeDot is the store primitive: it applies the dot to the sample of
// pixel index whose samples start at byte base of b's frame buffer,
// the destination read when the mode reads it, Combine, and a byte
// store in an 8-bit frame buffer or a word store otherwise, nothing
// for NoStore. Every store of a dot whose route is not the plain store
// goes through it. A wide op's store of a pixel with the MSB set, the
// pixels the VDP2 reads as RGB in mixed mode, then writes the pixel's
// 8-bit color (CombineWide) and its tag, the stored pixel with its
// erase group's current count. A wide op is a color calculation op,
// which never draws into an 8-bit frame buffer.
func storeDot(b *Buffers, p *PixelParams, index, base, pixel, gouraud uint32, dv *DotValues) {
	dst := uint32(0)
	if ReadsDestination(p) {
		dst = uint32(b.FB.U16BE(base + index*2))
	}
	out := Combine(p, dst, pixel, gouraud)
	if out == NoStore {
		return
	}
	if p.Is8bpp {
		b.FB.PutU8(base+index, uint8(out))
		return
	}
	b.FB.PutU16BE(base+index*2, uint16(out))
	if p.Wide == 0 || out&0x8000 == 0 {
		return
	}
	w := base/2 + index
	count := b.WideEraseCounts[wideGroup(p, index)]
	dstColor := uint32(0)
	if ReadsDestination(p) {
		dstColor = wideColorOf(b.WideColors, b.WideTags, w, dst, count)
	}
	b.WideColors[w] = CombineWide(p.CC, dst, dstColor, pixel, dv.GouraudWide)
	b.WideTags[w] = wideTag(out, count)
}

// wideGroup is the erase group of the pixel at physical index index of
// the frame buffer p draws into, from its native position: its row
// and column shifted down by the scale shift in rows of the native
// width (EraseGroup). A pixel's side sample shares it.
func wideGroup(p *PixelParams, index uint32) uint32 {
	width := uint32(p.FBWidth)
	return EraseGroup(index/width>>p.ScaleShift, index%width>>p.ScaleShift, width>>p.ScaleShift, 2)
}
