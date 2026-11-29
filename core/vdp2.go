// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import "github.com/user-none/erings/core/compute"

const (
	vdp2RegCount = 144        // 288 bytes / 2
	vdp2VRAMSize = 512 * 1024 // 512 KB
	vdp2CRAMSize = 4 * 1024   // 4 KB

	// Register indices (offset / 2)
	vdp2TVMD   = 0   // 0x0000
	vdp2EXTEN  = 1   // 0x0002 External Signal Enable Register
	vdp2TVSTAT = 2   // 0x0004
	vdp2VRSIZE = 3   // 0x0006
	vdp2HCNT   = 4   // 0x0008
	vdp2VCNT   = 5   // 0x000A
	vdp2RAMCTL = 7   // 0x000E
	vdp2BGON   = 16  // 0x0020
	vdp2MZCTL  = 17  // 0x0022
	vdp2SFSEL  = 18  // 0x0024
	vdp2SFCODE = 19  // 0x0026
	vdp2CHCTLA = 20  // 0x0028
	vdp2CHCTLB = 21  // 0x002A
	vdp2BMPNA  = 22  // 0x002C
	vdp2PNCN0  = 24  // 0x0030
	vdp2PNCN1  = 25  // 0x0032
	vdp2PNCN2  = 26  // 0x0034
	vdp2PNCN3  = 27  // 0x0036
	vdp2PLSZ   = 29  // 0x003A
	vdp2MPOFN  = 30  // 0x003C
	vdp2MPABN0 = 32  // 0x0040
	vdp2MPCDN0 = 33  // 0x0042
	vdp2MPABN1 = 34  // 0x0044
	vdp2MPCDN1 = 35  // 0x0046
	vdp2MPABN2 = 36  // 0x0048
	vdp2MPCDN2 = 37  // 0x004A
	vdp2MPABN3 = 38  // 0x004C
	vdp2MPCDN3 = 39  // 0x004E
	vdp2SCXIN0 = 56  // 0x0070
	vdp2SCXDN0 = 57  // 0x0072
	vdp2SCYIN0 = 58  // 0x0074
	vdp2SCYDN0 = 59  // 0x0076
	vdp2ZMXIN0 = 60  // 0x0078
	vdp2ZMXDN0 = 61  // 0x007A
	vdp2ZMYIN0 = 62  // 0x007C
	vdp2ZMYDN0 = 63  // 0x007E
	vdp2SCXIN1 = 64  // 0x0080
	vdp2SCXDN1 = 65  // 0x0082
	vdp2SCYIN1 = 66  // 0x0084
	vdp2SCYDN1 = 67  // 0x0086
	vdp2ZMXIN1 = 68  // 0x0088
	vdp2ZMXDN1 = 69  // 0x008A
	vdp2ZMYIN1 = 70  // 0x008C
	vdp2ZMYDN1 = 71  // 0x008E
	vdp2SCRCTL = 77  // 0x009A
	vdp2VCSTAU = 78  // 0x009C
	vdp2VCSTAL = 79  // 0x009E
	vdp2LSTA0U = 80  // 0x00A0
	vdp2LSTA0L = 81  // 0x00A2
	vdp2LSTA1U = 82  // 0x00A4
	vdp2LSTA1L = 83  // 0x00A6
	vdp2SCXN2  = 72  // 0x0090
	vdp2SCYN2  = 73  // 0x0092
	vdp2SCXN3  = 74  // 0x0094
	vdp2SCYN3  = 75  // 0x0096
	vdp2ZMCTL  = 76  // 0x0098
	vdp2WPSX0  = 96  // 0x00C0
	vdp2WPSY0  = 97  // 0x00C2
	vdp2WPEX0  = 98  // 0x00C4
	vdp2WPEY0  = 99  // 0x00C6
	vdp2WPSX1  = 100 // 0x00C8
	vdp2WPSY1  = 101 // 0x00CA
	vdp2WPEX1  = 102 // 0x00CC
	vdp2WPEY1  = 103 // 0x00CE
	vdp2WCTLA  = 104 // 0x00D0
	vdp2WCTLB  = 105 // 0x00D2
	vdp2LWTA0U = 108 // 0x00D8
	vdp2LWTA0L = 109 // 0x00DA
	vdp2LWTA1U = 110 // 0x00DC
	vdp2LWTA1L = 111 // 0x00DE
	vdp2SPCTL  = 112 // 0x00E0
	vdp2SDCTL  = 113 // 0x00E2
	vdp2LNCLEN = 116 // 0x00E8
	vdp2SFPRMD = 117 // 0x00EA
	vdp2CRAOFA = 114 // 0x00E4
	vdp2CCCTL  = 118 // 0x00EC
	vdp2SFCCMD = 119 // 0x00EE
	vdp2PRISA  = 120 // 0x00F0
	vdp2PRISB  = 121 // 0x00F2
	vdp2PRISC  = 122 // 0x00F4
	vdp2PRISD  = 123 // 0x00F6
	vdp2PRINA  = 124 // 0x00F8
	vdp2PRINB  = 125 // 0x00FA
	vdp2CCRSA  = 128 // 0x0100
	vdp2CCRSB  = 129 // 0x0102
	vdp2CCRSC  = 130 // 0x0104
	vdp2CCRSD  = 131 // 0x0106
	vdp2CCRNA  = 132 // 0x0108
	vdp2CCRNB  = 133 // 0x010A
	vdp2CLOFEN = 136 // 0x0110
	vdp2CLOFSL = 137 // 0x0112
	vdp2COAR   = 138 // 0x0114
	vdp2COAG   = 139 // 0x0116
	vdp2COAB   = 140 // 0x0118
	vdp2COBR   = 141 // 0x011A
	vdp2COBG   = 142 // 0x011C
	vdp2COBB   = 143 // 0x011E
	vdp2BMPNB  = 23  // 0x002E
	vdp2PNCR   = 28  // 0x0038
	vdp2MPOFR  = 31  // 0x003E
	vdp2MPABRA = 40  // 0x0050
	vdp2MPCDRA = 41  // 0x0052
	vdp2MPEFRA = 42  // 0x0054
	vdp2MPGHRA = 43  // 0x0056
	vdp2MPIJRA = 44  // 0x0058
	vdp2MPKLRA = 45  // 0x005A
	vdp2MPMNRA = 46  // 0x005C
	vdp2MPOPRA = 47  // 0x005E
	vdp2MPABRB = 48  // 0x0060
	vdp2MPCDRB = 49  // 0x0062
	vdp2MPEFRB = 50  // 0x0064
	vdp2MPGHRB = 51  // 0x0066
	vdp2MPIJRB = 52  // 0x0068
	vdp2MPKLRB = 53  // 0x006A
	vdp2MPMNRB = 54  // 0x006C
	vdp2MPOPRB = 55  // 0x006E
	vdp2LCTAU  = 84  // 0x00A8
	vdp2LCTAL  = 85  // 0x00AA
	vdp2BKTAU  = 86  // 0x00AC
	vdp2BKTAL  = 87  // 0x00AE
	vdp2RPMD   = 88  // 0x00B0
	vdp2RPRCTL = 89  // 0x00B2
	vdp2KTCTL  = 90  // 0x00B4
	vdp2KTAOF  = 91  // 0x00B6
	vdp2OVPNRA = 92  // 0x00B8
	vdp2OVPNRB = 93  // 0x00BA
	vdp2RPTAU  = 94  // 0x00BC
	vdp2RPTAL  = 95  // 0x00BE
	vdp2WCTLC  = 106 // 0x00D4
	vdp2WCTLD  = 107 // 0x00D6
	vdp2CRAOFB = 115 // 0x00E6
	vdp2PRIR   = 126 // 0x00FC
	vdp2CCRR   = 134 // 0x010C
	vdp2CCRLB  = 135 // 0x010E

	// TVSTAT bits
	tvstatPAL    = 1 << 0
	tvstatODD    = 1 << 1
	tvstatHBLANK = 1 << 2
	tvstatVBLANK = 1 << 3

	// Active system cycles per scanline. The pixel clock is
	// system clock / 4 in normal modes, so active = pixels * 4.
	// The total per-line cycle budget is owned by the Emulator
	// (derived from the documented system clock); only the active
	// region is needed here, for H-blank detection.
	activeSystemCycles320 = 1280
	activeSystemCycles352 = 1408

	// Lines per frame
	linesNTSC = 263
	linesPAL  = 313

	// Maximum framebuffer dimensions (Hi-Res B + double-density interlace + PAL 256)
	maxHeight = 512

	// frameBlack is an opaque black output frame pixel.
	frameBlack = 0xFF000000
)

// exbgSource provides decoded external-image frames for EXBG (the
// MPEG card's video output). Implemented by CDBlock.
type exbgSource interface {
	// MpegFrameRGB returns the newest frame as decoded colors, read
	// in place: the slice is owned by the caller until the next call.
	// ok is false when no displayable frame exists.
	MpegFrameRGB() (rgb []uint32, w, h int, ok bool)
}

// VDP2 implements the Sega Saturn Video Display Processor 2.
type VDP2 struct {
	regs [vdp2RegCount]uint16
	vram []byte
	cram []byte

	activeWidth uint16 // 320, 352, 640, or 704

	// EXBG external image input (MPEG card decoded video). The source
	// is polled once per frame; the pixels feed the NBG1 slot when
	// EXBGEN (EXTEN bit 0) is set. exbgBuf references the source's
	// consumer-owned triple-buffer slot: stable until the next poll,
	// never copied.
	exbgSrc exbgSource
	exbgBuf []uint32 // decoded colors, exbgW*exbgH
	exbgW   int
	exbgH   int
	exbgOK  bool // frame latched this frame

	// Display-window placement latched with the frame ($A1): picture
	// top-left on screen, visible extent, and source-side offset.
	// exbgSized false = no window configured, map 1:1 from the origin.
	exbgDX, exbgDY     int
	exbgDW, exbgDH     int
	exbgSX, exbgSY     int
	exbgRatX, exbgRatY int // source step per display pixel, thousandths
	exbgSized          bool

	// Display mode state
	hiRes     bool  // HRESO bit 1 set (640/704 mode)
	interlace uint8 // 0=non-interlace, 2=single-density, 3=double-density

	// Timing state
	lineCycle    uint32 // Current system clock position within line
	vLine        uint16 // Current scanline
	oddField     bool   // Current field (true=odd)
	hblankRaised bool   // this line's H-Blank-IN delivered; cleared with lineCycle

	// HV counter latch. HCNT/VCNT return latched snapshots captured
	// on CPU read of EXTEN (with EXLTEN=0), not live values.
	latchedLineCycle uint32
	latchedVLine     uint16
	latchedHiRes     bool
	latchedInterlace uint8
	latchedOddField  bool
	exltfg           bool

	// Cached timing parameters
	clock352           bool // horizontal mode selects the 352 system clock (else 320)
	activeSystemCycles uint32
	linesPerFrame      uint16
	activeLines        uint16
	pal                bool

	// Per-scanline RPRCTL re-read arm bits, indexed by raster line. An
	// SH-2 write to RPRCTL records its bits at the line the write occurs
	// on (v.vLine); the renderer consumes the entry for the line it is
	// drawing. The RPRCTL re-read bits self-clear after each line per
	// VDP2 manual Sec 6.3, so the table is the per-line arm state: bits
	// 0-2 are parameter A (Xst/Yst/KAst), bits 8-10 parameter B. Reset
	// each frame by RunFrame while the workers are parked. Sized to
	// maxHeight to cover every raster line including the vertical blank.
	rprArm [maxHeight]uint16

	// Per-scanline SCYN write capture, 11.8 fixed point per NBG screen,
	// indexed by the raster line the write occurred on; scynSet marks
	// recorded entries. BeginLine consumes them as vertical counter
	// reloads. Reset each frame.
	scynRec [maxHeight][4]int32
	scynSet [maxHeight][4]bool

	// SCYN values captured by EndFrame, 11.8 fixed point per NBG
	// screen. The NBG vertical counters load from SCYN at the top of
	// the display, so the load value is the register content at the
	// frame boundary. By the time BeginFrame reads the register file
	// for the new frame it may already hold that frame's mid-display
	// raster writes, so BeginFrame seeds the counters from this
	// capture instead.
	scynFrame [4]int32

	// VDP1 frame buffer the frame's sprite layer samples, and the row
	// being rendered. Written only at BeginLine entry from its
	// arguments.
	lineFB vdp1FBView
	lineY  int

	// Rotated-read coordinates for the line's sprite framebuffer
	// samples, prepared by BeginLine when lineFB is rotated: .10 FP
	// read coordinate at Hcnt=0 and per-dot movement from rotation
	// parameter A.
	lineSprRot struct {
		enabled      bool
		baseX, baseY int64
		dx, dy       int64
	}

	// Line state prepared by BeginLine and consumed at the row's render
	// point: whether the row renders at all. The row's chain and params
	// are its record (vdp2_rows.go).
	lineActive bool

	// regsDirty is set by register writes; BeginLine re-decodes the
	// register-derived line state only when set (or at a frame's first
	// line), so quiet lines skip the decode.
	regsDirty bool

	// CRAM color cache: per-pixel color lookup is a table index
	// instead of a CRAM read plus RGB conversion. Invalidated by CRAM
	// writes; rebuilt at the next BeginLine, so CRAM writes take
	// effect on the following line.
	// palette is CRAM decoded per entry for cramCacheMode (render
	// vdp2.PaletteEntry). BeginLine rebuilds it when a RAMCTL write has
	// cleared cramCacheValid; a CRAM write updates the entry it lands
	// in, so the palette stays valid through the line.
	palette        compute.Palette
	cramCacheMode  uint32
	cramCacheMask  uint32
	cramCacheValid bool

	// The palette entries changed since a renderer last took them
	// (takePaletteChanges): the lowest and highest entry index,
	// meaningful while paletteChanged is set. An entry update widens
	// the range to its entry and a rebuild sets it to every entry of
	// the mode.
	paletteLo      uint32
	paletteHi      uint32
	paletteChanged bool

	// Row window state built by BeginLine (buildLineWindows) and
	// consumed by the composite setup, and the sibling row's with
	// deinterlacing on (siblingLineSetup).
	lineWin    lineWindows
	siblingWin lineWindows

	// rows holds the per-row render state BeginLine builds
	// (vdp2_rows.go). Both renderers consume it.
	rows frameRows

	// enhance is the enhancement state (enhance.go): the configuration
	// the emulator set, which the enhanced renderers and the shared
	// derivation code read.
	enhance enhanceState

	// Dirty page maps of VRAM and CRAM (vdp2_delta.go): every write
	// marks its page, and the GPU renderer takes the marked pages at
	// a row's first render point to deliver the memory the row reads.
	vramDirty pageDirty
	cramDirty pageDirty

	// Per-line register capture: with regCapture set, the raster
	// timebase records the register block as its line counter
	// advances, on the CPU side, and BeginLine reads the record for
	// its line instead of the live registers, so a row's registers
	// are those in force when its line began regardless of how far
	// the walker trails. regDirtyLine records whether any register
	// was written during the line before; forceDecode makes the
	// frame's first BeginLine decode the line state.
	regCapture   bool
	regLines     [][vdp2RegCount]uint16
	regDirtyLine []bool
	forceDecode  bool

	// Render state. Frame-scoped fields (geometry, field parity,
	// DISP, rotation parameters) are sampled by BeginFrame; the rest
	// refreshes per line in BeginLine so register writes take effect
	// on the following line.
	frame vdp2Frame

	// SCU reference for interrupt signaling
	scu *SCU
}

// NewVDP2 creates a new VDP2 instance with VRAM and CRAM allocated.
func NewVDP2(scu *SCU) *VDP2 {
	v := &VDP2{
		vram:     make([]byte, vdp2VRAMSize),
		cram:     make([]byte, vdp2CRAMSize),
		scu:      scu,
		oddField: true,
	}
	v.rows.lines = make([]lineRecord, rowRecordMax)
	v.recalcTiming()
	// Prime the frame-scoped state so geometry accessors
	// (FramebufferStride, DisplayHeight) report sane values before the
	// first RunFrame.
	v.BeginFrame()
	return v
}

// Reset clears the VDP2 registers, VRAM/CRAM, and field-parity state to
// power-on defaults. Called during CKCHG/SYSRES. The line counter
// (vLine, lineCycle) is intentionally preserved: it represents the
// emulator's continuous scanline-time position, not register state.
// Zeroing it mid-RunFrame would desynchronize it from the outer-loop
// counter that drives per-line tier ticks and VBI/VBO dispatch,
// shifting drawing windows for games that issue CKCHG during boot.
func (v *VDP2) Reset() {
	v.oddField = true
	v.exltfg = false
	for i := range v.regs {
		v.regs[i] = 0
	}
	clear(v.vram)
	clear(v.cram)
	v.recalcTiming()
	// Every page changed, and the per-line register records follow
	// the cleared registers. Runs between frames.
	v.markAllPages()
	v.cramCacheValid = false
	v.SetRegCapture(v.regCapture)
}

// ResetRegisters zeros the register file to power-on values, leaving VRAM,
// CRAM, and the field/line counters intact. Models the VDP2 register reset
// the SMPC CKCHG performs; VRAM is reloaded by the game after the clock
// change and the line counters must survive a mid-frame reset.
func (v *VDP2) ResetRegisters() {
	for i := range v.regs {
		v.regs[i] = 0
	}
	v.cramCacheValid = false
	v.recalcTiming()
	v.SetRegCapture(v.regCapture)
}

// SetEXBGSource wires the external-image provider (the CD block's
// MPEG frame latch). Called once at emulator construction.
func (v *VDP2) SetEXBGSource(src exbgSource) {
	v.exbgSrc = src
}

// SetPAL sets the PAL/NTSC mode and recalculates timing parameters.
func (v *VDP2) SetPAL(pal bool) {
	v.pal = pal
	v.recalcTiming()
}

// IsPAL reports whether VDP2 is configured for PAL (vs NTSC).
func (v *VDP2) IsPAL() bool { return v.pal }

// Read returns the 16-bit register value at the given byte offset.
// TVSTAT, HCNT, and VCNT are computed from timing state. Reading
// EXTEN with EXLTEN=0 latches the HV counters. Reading TVSTAT clears
// the EXLTFG flag.
func (v *VDP2) Read(offset uint32) uint16 {
	idx := offset / 2
	if idx >= vdp2RegCount {
		return 0
	}

	switch idx {
	case vdp2EXTEN:
		val := v.regs[idx]
		if val&0x0200 == 0 {
			v.latchHV()
		}
		return val
	case vdp2TVSTAT:
		stat := v.buildTVSTAT()
		v.exltfg = false
		return stat
	case vdp2VRSIZE:
		return 0 // 4Mbit, bit 15 = 0
	case vdp2HCNT:
		return v.buildHCNT()
	case vdp2VCNT:
		return v.buildVCNT()
	default:
		return v.regs[idx]
	}
}

// ReadInternal returns the stored register value with no side effects.
// Used by bus byte-write RMW paths that must not disturb latch state.
func (v *VDP2) ReadInternal(offset uint32) uint16 {
	idx := offset / 2
	if idx >= vdp2RegCount {
		return 0
	}
	return v.regs[idx]
}

// Write stores a 16-bit value at the given byte offset.
// Writes to read-only registers (TVSTAT, HCNT, VCNT, VRSIZE) are ignored.
func (v *VDP2) Write(offset uint32, val uint16) {
	idx := offset / 2
	if idx >= vdp2RegCount {
		return
	}

	// RPRCTL re-read arm: per VDP2 manual Sec 6.3 the Xst/Yst/KAst
	// re-read enable bits are read for the next line then self-clear, so
	// they are captured per scanline rather than held frame-scoped.
	// Record the armed bits at the raster line the SH-2 is on; the
	// renderer consumes the entry for the line it draws. OR so multiple
	// writes within a line accumulate.
	if idx == vdp2RPRCTL && int(v.vLine) < len(v.rprArm) {
		v.rprArm[v.vLine] |= val & 0x0707
	}

	// Mid-display SCYN writes: per VDP2 manual Sec 5.1 the screen
	// scroll value can be changed during the horizontal retrace to
	// take effect in the middle of the image screen. Record the write
	// at the raster line it occurred on; BeginLine applies it from the
	// following line, with per-screen-class semantics (NBG0/1 formula
	// base replace, NBG2/3 counter reload - see the BeginLine rebase).
	// The last write within a line wins.
	if int(v.vLine) < len(v.scynRec) {
		switch idx {
		case vdp2SCYIN0:
			v.scynRec[v.vLine][0] = int32(val&0x7FF)<<8 | int32((v.regs[vdp2SCYDN0]>>8)&0xFF)
			v.scynSet[v.vLine][0] = true
		case vdp2SCYIN1:
			v.scynRec[v.vLine][1] = int32(val&0x7FF)<<8 | int32((v.regs[vdp2SCYDN1]>>8)&0xFF)
			v.scynSet[v.vLine][1] = true
		case vdp2SCYN2:
			v.scynRec[v.vLine][2] = int32(val&0x7FF) << 8
			v.scynSet[v.vLine][2] = true
		case vdp2SCYN3:
			v.scynRec[v.vLine][3] = int32(val&0x7FF) << 8
			v.scynSet[v.vLine][3] = true
		}
	}

	switch idx {
	case vdp2TVSTAT, vdp2VRSIZE, vdp2HCNT, vdp2VCNT:
		// Read-only, ignore writes
		return
	case vdp2TVMD:
		v.regs[idx] = val
		v.recalcTiming()
	case vdp2RAMCTL:
		v.regs[idx] = val
		// The CRAM mode (bits 13:12) selects the color cache's entry
		// format and mask.
		v.cramCacheValid = false
	default:
		v.regs[idx] = val
	}
	v.regsDirty = true
}

// ReadVRAM reads a byte from VDP2 VRAM.
func (v *VDP2) ReadVRAM(addr uint32) uint8 {
	return v.vram[addr&(vdp2VRAMSize-1)]
}

// WriteVRAM writes a byte to VDP2 VRAM.
func (v *VDP2) WriteVRAM(addr uint32, val uint8) {
	addr &= vdp2VRAMSize - 1
	v.vram[addr] = val
	v.markVRAMPage(addr)
}

// ReadVRAM16 reads a big-endian 16-bit value from VDP2 VRAM.
func (v *VDP2) ReadVRAM16(addr uint32) uint16 {
	addr &= vdp2VRAMSize - 2
	return uint16(v.vram[addr])<<8 | uint16(v.vram[addr+1])
}

// WriteVRAM16 writes a big-endian 16-bit value to VDP2 VRAM.
func (v *VDP2) WriteVRAM16(addr uint32, val uint16) {
	addr &= vdp2VRAMSize - 2
	v.vram[addr] = uint8(val >> 8)
	v.vram[addr+1] = uint8(val)
	v.markVRAMPage(addr)
}

// ReadVRAM32 reads a big-endian 32-bit value from VDP2 VRAM.
func (v *VDP2) ReadVRAM32(addr uint32) uint32 {
	addr &= vdp2VRAMSize - 4
	return uint32(v.vram[addr])<<24 | uint32(v.vram[addr+1])<<16 |
		uint32(v.vram[addr+2])<<8 | uint32(v.vram[addr+3])
}

// WriteVRAM32 writes a big-endian 32-bit value to VDP2 VRAM.
func (v *VDP2) WriteVRAM32(addr uint32, val uint32) {
	addr &= vdp2VRAMSize - 4
	v.vram[addr] = uint8(val >> 24)
	v.vram[addr+1] = uint8(val >> 16)
	v.vram[addr+2] = uint8(val >> 8)
	v.vram[addr+3] = uint8(val)
	v.markVRAMPage(addr)
}

// ReadCRAM reads a byte from VDP2 Color RAM.
func (v *VDP2) ReadCRAM(addr uint32) uint8 {
	return v.cram[addr&(vdp2CRAMSize-1)]
}

// WriteCRAM writes a byte to VDP2 Color RAM.
// In CRAM mode 0, writes are mirrored between lower and upper 2KB halves.
func (v *VDP2) WriteCRAM(addr uint32, val uint8) {
	addr &= vdp2CRAMSize - 1
	mirrored := (v.regs[vdp2RAMCTL]>>12)&0x03 == 0
	v.cram[addr] = val
	v.markCRAMPage(addr)
	if mirrored {
		v.cram[addr^0x800] = val // mirror to other half
		v.markCRAMPage(addr ^ 0x800)
	}
	if v.cramCacheValid {
		v.updatePaletteEntry(addr)
	}
}

// ReadCRAM16 reads a big-endian 16-bit value from VDP2 Color RAM.
func (v *VDP2) ReadCRAM16(addr uint32) uint16 {
	addr &= vdp2CRAMSize - 2
	return uint16(v.cram[addr])<<8 | uint16(v.cram[addr+1])
}

// WriteCRAM16 writes a big-endian 16-bit value to VDP2 Color RAM.
func (v *VDP2) WriteCRAM16(addr uint32, val uint16) {
	v.WriteCRAM(addr, uint8(val>>8))
	v.WriteCRAM(addr+1, uint8(val))
}

// ReadCRAM32 reads a big-endian 32-bit value from VDP2 Color RAM.
func (v *VDP2) ReadCRAM32(addr uint32) uint32 {
	addr &= vdp2CRAMSize - 4
	return uint32(v.cram[addr])<<24 | uint32(v.cram[addr+1])<<16 |
		uint32(v.cram[addr+2])<<8 | uint32(v.cram[addr+3])
}

// WriteCRAM32 writes a big-endian 32-bit value to VDP2 Color RAM.
func (v *VDP2) WriteCRAM32(addr uint32, val uint32) {
	v.WriteCRAM(addr, uint8(val>>24))
	v.WriteCRAM(addr+1, uint8(val>>16))
	v.WriteCRAM(addr+2, uint8(val>>8))
	v.WriteCRAM(addr+3, uint8(val))
}

// cramMode returns the current CRAM mode from RAMCTL bits 13:12.
func (v *VDP2) cramMode() uint8 {
	return uint8((v.regs[vdp2RAMCTL] >> 12) & 0x03)
}

// Is352Clock reports whether the current horizontal mode runs on the 352
// system clock (352/704). False means the 320 clock (320/640). The Emulator
// uses this plus IsPAL to select the documented crystal frequency.
func (v *VDP2) Is352Clock() bool { return v.clock352 }

// LinesPerFrame returns the total number of scanlines per frame.
func (v *VDP2) LinesPerFrame() uint16 { return v.linesPerFrame }

// ActiveLines returns the number of active display lines.
func (v *VDP2) ActiveLines() uint16 { return v.activeLines }

// effectiveInterlace returns the interlace mode actually in effect for
// display output. Per VDP2 manual section 4.11, when LSMD=3 is programmed
// and any NBG mosaic enable bit is set, the screen "is made to be
// displayed by the single-density interlace mode". The downgrade is a
// display-density change only: screen coordinate generation (layer
// vertical stepping, per-displayed-line table walks, window coordinate
// spaces) stays in the programmed double-density space (frame.lsmd3);
// only output geometry (DisplayHeight, frameOutRowAt, the geometry-change
// blank) consults this helper.
func (v *VDP2) effectiveInterlace() uint8 {
	if v.interlace == 3 {
		// MZCTL bits 3:0 = N3MZE, N2MZE, N1MZE, N0MZE (NBG3..NBG0).
		// RBG mosaic (bit 4) is horizontal-only and does not trigger the
		// downgrade; only the NBG enables do.
		if v.regs[vdp2MZCTL]&0x000F != 0 {
			return 2
		}
	}
	return v.interlace
}

// DisplayHeight returns the number of rows in the output framebuffer.
// LSMD=3 double-density interlace doubles the displayed vertical
// resolution; LSMD=3 with NBG mosaic enabled falls back to single-density
// (non-doubled) per VDP2 manual section 4.11.
//
// Reads the BeginFrame sample, not live registers: the value must
// describe the frame that was actually rendered, or a mid-frame mode
// change would make the host interpret the framebuffer with geometry
// the renderer did not use (sheared/garbled output for that frame).
func (v *VDP2) DisplayHeight() int {
	if v.frame.effIntl == 3 {
		return v.frame.height * 2
	}
	return v.frame.height
}

// fieldBit returns 1 when the current field to be drawn is odd, 0
// otherwise. Always returns 0 outside effective LSMD=3 so callers can use
// the result unconditionally in row index math.
func (v *VDP2) fieldBit() int {
	if v.effectiveInterlace() == 3 && v.oddField {
		return 1
	}
	return 0
}

// ActiveWidth returns the number of active pixels per line.
func (v *VDP2) ActiveWidth() uint16 { return v.activeWidth }

// FramebufferStride returns the stride (bytes per row) of the frame
// the renderers write. Reads the BeginFrame sample for the same
// reason as DisplayHeight: it must match the geometry the frame was
// rendered at.
func (v *VDP2) FramebufferStride() int { return v.frame.width * 4 }

// inHBlank reports whether the line has passed the end of its active
// display area and is in horizontal blanking (the TVSTAT HBLANK
// condition).
func (v *VDP2) inHBlank() bool {
	return v.lineCycle >= v.activeSystemCycles
}

// TickSystemCycles advances the intra-line cycle position (TVSTAT
// HBLANK, H/V latch) and raises H-Blank-IN as the line enters
// horizontal blanking. Line advancement is driven by EndLine/EndFrame
// from the emulator frame loop.
func (v *VDP2) TickSystemCycles(cycles uint32) {
	v.lineCycle += cycles

	// H-Blank-IN is delivered once per display line as the line enters
	// horizontal blanking, not at the line boundary: the SCU timers key
	// off it, and per SCU manual Sec 2.2 Figures 2.12/2.13 they operate
	// across the display area with the non-display area outside the
	// count.
	if v.inHBlank() && !v.hblankRaised && v.vLine < v.activeLines {
		v.hblankRaised = true
		v.scu.RaiseHBlankIN(v.vLine)
	}
}

// vblankOutLine returns the raster line where the V-Blank signal
// deasserts and the SCU V-Blank-OUT interrupt fires. Per VDP2 manual
// Sec 2.3 Figure 2.2 the standard display area is the setting display
// area plus the border area. The vertical blank interval lies
// outside it, so V-Blank ends at the start of the top border. The
// border size is from Sec 2.4: the VRESO table caps the vertical
// resolution at 240 lines on NTSC and 256 on PAL, and resolution
// increments "are added to the top and bottom of the screen without
// changing the screen's center". The top border is
// (raster - activeLines)/2 lines. Per SCU manual Sec 2.2 the
// V-Blank-OUT interrupt "indicates the beginning of a display" and
// occurs an interval before the actual display materializes. With no
// border (240-line NTSC, 256-line PAL settings) this returns
// linesPerFrame and the interrupt fires at the frame boundary.
func (v *VDP2) vblankOutLine() uint16 {
	raster := uint16(240)
	if v.pal {
		raster = 256
	}
	if v.activeLines >= raster {
		return v.linesPerFrame
	}
	return v.linesPerFrame - (raster-v.activeLines)/2
}

// EndLine advances the line counter at a scanline boundary. Called by
// the frame loop for every line except the last of the frame.
func (v *VDP2) EndLine() {
	v.lineCycle = 0
	v.hblankRaised = false
	v.vLine++
	v.lineBegan()

	if v.vLine == v.activeLines {
		v.scu.RaiseVBlankIN()
	}
	if v.vLine == v.vblankOutLine() {
		v.scu.RaiseVBlankOUT()
	}
}

// EndFrame wraps the line counter at the frame boundary. Called by
// the frame loop after the last line of the frame.
func (v *VDP2) EndFrame() {
	v.lineCycle = 0
	v.hblankRaised = false
	v.vLine = 0
	v.lineBegan()
	v.oddField = !v.oddField

	// Top-of-display capture for the NBG vertical counters
	v.scynFrame[0] = int32(v.regs[vdp2SCYIN0]&0x7FF)<<8 | int32(v.regs[vdp2SCYDN0]>>8)
	v.scynFrame[1] = int32(v.regs[vdp2SCYIN1]&0x7FF)<<8 | int32(v.regs[vdp2SCYDN1]>>8)
	v.scynFrame[2] = int32(v.regs[vdp2SCYN2]&0x7FF) << 8
	v.scynFrame[3] = int32(v.regs[vdp2SCYN3]&0x7FF) << 8

	// With no border the V-Blank signal runs to the frame boundary and
	// V-Blank-OUT fires here; with a border EndLine raised it at the
	// top-border start.
	if v.vblankOutLine() >= v.linesPerFrame {
		v.scu.RaiseVBlankOUT()
	}
}

// lineBegan runs as the line counter enters a new line, on the CPU
// side: with regCapture set it records the register block as the
// line's registers, so the walker's BeginLine for this line reads
// the registers in force when the line began. The dirty flag the
// register writes set is consumed into the line's record.
func (v *VDP2) lineBegan() {
	if !v.regCapture {
		return
	}
	if int(v.vLine) >= len(v.regLines) {
		return
	}
	v.regLines[v.vLine] = v.regs
	v.regDirtyLine[v.vLine] = v.regsDirty
	v.regsDirty = false
}

// SetRegCapture turns per-line register capture on or off. The
// emulator enables it for both renderers; VDP2 instances driven
// without the raster timebase read the live registers.
func (v *VDP2) SetRegCapture(on bool) {
	if on && v.regLines == nil {
		v.regLines = make([][vdp2RegCount]uint16, rowRecordMax)
		v.regDirtyLine = make([]bool, rowRecordMax)
	}
	v.regCapture = on
	if on {
		for i := range v.regLines {
			v.regLines[i] = v.regs
			v.regDirtyLine[i] = true
		}
	}
	v.regsDirty = true
}

// buildTVSTAT computes the TVSTAT register from current timing state.
func (v *VDP2) buildTVSTAT() uint16 {
	var stat uint16

	if v.pal {
		stat |= tvstatPAL
	}
	// ODD is the scan field parity in interlace (VDP2 manual Sec 2.5,
	// screen status register, Scan Field Flag bit description: 0 =
	// during even field scan, 1 = during odd field scan). For
	// non-interlace the same description states the flag "is always
	// 1", but software establishes that it reads 0 during the active
	// scan: a library frame-sync routine shared by multiple games
	// spins on ODD=1 as a wait-for-vertical-retrace gate, both with
	// the display on and off (so it cannot depend on the TVMD DISP
	// bit, Sec 2.4), and games deadlock or race if the wait releases
	// mid-scan. The flag is therefore modeled as the vertical retrace
	// window, with the manual's "always 1" holding for reads during
	// the retrace.
	if v.interlace != 0 {
		if v.oddField {
			stat |= tvstatODD
		}
	} else if v.vLine >= v.activeLines {
		stat |= tvstatODD
	}
	if v.inHBlank() {
		stat |= tvstatHBLANK
	}
	if v.vLine >= v.activeLines {
		stat |= tvstatVBLANK
	}
	if v.exltfg {
		stat |= 1 << 9
	}

	return stat
}

// latchHV snapshots the current H/V counters and active mode into
// the latched* fields, and raises EXLTFG. Called on CPU read of
// EXTEN with EXLTEN=0 per PDF Sec 2.5 page 19.
func (v *VDP2) latchHV() {
	v.latchedLineCycle = v.lineCycle
	v.latchedVLine = v.vLine
	v.latchedHiRes = v.hiRes
	v.latchedInterlace = v.interlace
	v.latchedOddField = v.oddField
	v.exltfg = true
}

// buildHCNT formats the latched H counter per Table 2.3. In normal
// modes the 9-bit H[8:0] value is placed in HCT[9:1] with HCT0 clear.
// In hi-res modes the full 10-bit H[9:0] value occupies HCT[9:0].
// The pixel clock is the system clock / 4 in normal modes and the
// system clock / 2 in hi-res modes, derived from Table 2.3 bit widths
// and the VRAM cycle structure in Sec 3.3.
func (v *VDP2) buildHCNT() uint16 {
	if v.latchedHiRes {
		return uint16((v.latchedLineCycle >> 1) & 0x03FF)
	}
	return uint16(((v.latchedLineCycle >> 2) & 0x01FF) << 1)
}

// buildVCNT formats the latched V counter per Table 2.4. The 9-bit
// V[8:0] value is placed in VCT[9:1]. In double-density interlace,
// VCT0 carries the field flag (0=odd, 1=even) which is inverted
// relative to the TVSTAT ODD bit convention. The field flag is part of
// the latched snapshot (it reads as latched V counter data per the
// manual), so it uses latchedOddField rather than the live field.
func (v *VDP2) buildVCNT() uint16 {
	val := uint16((v.latchedVLine & 0x01FF) << 1)
	if v.latchedInterlace == 3 && !v.latchedOddField {
		val |= 0x0001
	}
	return val
}

// recalcTiming updates cached timing parameters from TVMD and PAL flag.
// Only NTSC/PAL TV modes are supported; exclusive monitor modes (HRESO
// bit 2) are ignored and treated as the equivalent TV mode.
func (v *VDP2) recalcTiming() {
	tvmd := v.regs[vdp2TVMD]
	hreso := tvmd & 0x03

	// Horizontal resolution from HRESO bits 1:0
	switch hreso {
	case 0:
		v.activeWidth = 320
	case 1:
		v.activeWidth = 352
	case 2:
		v.activeWidth = 640
	case 3:
		v.activeWidth = 704
	}

	v.hiRes = hreso&0x02 != 0

	// System clock family: 640 shares 320's clock, 704 shares 352's clock
	// (HRESO bit 0). The Emulator owns the per-line cycle budget and reads
	// this via Is352Clock(); VDP2 keeps only the active-region width here.
	v.clock352 = hreso&0x01 != 0
	if v.clock352 {
		v.activeSystemCycles = activeSystemCycles352
	} else {
		v.activeSystemCycles = activeSystemCycles320
	}

	// Interlace mode from LSMD bits 7:6
	lsmd := (tvmd >> 6) & 0x03
	v.interlace = uint8(lsmd)
	if lsmd == 1 {
		v.interlace = 0 // prohibited setting, treat as non-interlace
	}

	// Vertical resolution from VRESO bits 5:4
	switch (tvmd >> 4) & 0x03 {
	case 0:
		v.activeLines = 224
	case 1:
		v.activeLines = 240
	case 2:
		v.activeLines = 256
	default:
		v.activeLines = 224
	}

	if v.pal {
		v.linesPerFrame = linesPAL
	} else {
		v.linesPerFrame = linesNTSC
	}
}
