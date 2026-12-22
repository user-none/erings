// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package adapter exposes the erings Saturn core through the eblitui
// coreif interfaces so it can run under the eblitui desktop UI.
package adapter

import (
	"strconv"
	"strings"

	"github.com/user-none/eblitui/coreif"
	"github.com/user-none/erings"
	"github.com/user-none/erings/core"
)

// Saturn input bit layout, matching core.Emulator.SetInput: d-pad on
// bits 0-3, then A..Start on bits 4-12.
const (
	btnUp = iota
	btnDown
	btnLeft
	btnRight
	btnA
	btnB
	btnC
	btnX
	btnY
	btnZ
	btnL
	btnR
	btnStart
)

func saturnButtons() []coreif.Button {
	return []coreif.Button{
		{Name: "A", ID: btnA, DefaultKey: "J", DefaultPad: "X"},
		{Name: "B", ID: btnB, DefaultKey: "K", DefaultPad: "A"},
		{Name: "C", ID: btnC, DefaultKey: "L", DefaultPad: "B"},
		{Name: "X", ID: btnX, DefaultKey: "U", DefaultPad: "L1"},
		{Name: "Y", ID: btnY, DefaultKey: "I", DefaultPad: "Y"},
		{Name: "Z", ID: btnZ, DefaultKey: "O", DefaultPad: "R1"},
		{Name: "L", ID: btnL, DefaultKey: "C", DefaultPad: "L2"},
		{Name: "R", ID: btnR, DefaultKey: "N", DefaultPad: "R2"},
		{Name: "Start", ID: btnStart, DefaultKey: "Enter", DefaultPad: "Start"},
	}
}

// Factory creates Saturn emulator instances and provides system metadata.
type Factory struct{}

// SystemInfo returns Saturn system metadata for the UI.
func (f *Factory) SystemInfo() coreif.SystemInfo {
	return coreif.SystemInfo{
		ConsoleName:      "Sega Saturn",
		ScreenWidth:      704,
		ScreenHeight:     512,
		PixelAspectRatio: 1.0,
		SampleRate:       44100,
		Buttons:          saturnButtons(),
		Players:          2,
		Analog:           coreif.AnalogInfo{Sticks: 1, Triggers: []int{btnL, btnR}},
		Disc:             true,
		BigEndianMemory:  true,
		CoreName:         erings.CoreName,
		CoreVersion:      erings.Version,
		SerializeSize:    core.SerializeSize(),
		CoreOptions: []coreif.CoreOption{
			{
				Key:         "fast_boot",
				Label:       "Fast Boot",
				Description: "Skip BIOS animation screens",
				Type:        coreif.CoreOptionBool,
				Default:     "true",
				Category:    coreif.CoreOptionCategoryCore,
			},
			{
				Key:         "upscale",
				Label:       "Internal Resolution",
				Description: "Render at a multiple of the native resolution",
				Type:        coreif.CoreOptionSelect,
				Default:     "1x",
				Values:      core.UpscaleNames(),
				Category:    coreif.CoreOptionCategoryVideo,
				PerGame:     true,
			},
			{
				Key:         "deinterlace",
				Label:       "Deinterlace",
				Description: "Remove comb artifacts in interlaced games",
				Type:        coreif.CoreOptionBool,
				Default:     "false",
				Category:    coreif.CoreOptionCategoryVideo,
				PerGame:     true,
			},
			{
				Key:         "mesh_transparency",
				Label:       "Mesh Transparency",
				Description: "Show checkerboard shadows and effects, on sprites and backgrounds, as 50% transparency",
				Type:        coreif.CoreOptionBool,
				Default:     "false",
				Category:    coreif.CoreOptionCategoryVideo,
				PerGame:     true,
			},
			{
				Key:         "expanded_color",
				Label:       "Expanded Color",
				Description: "Use the full color range and smooth shading and blending",
				Type:        coreif.CoreOptionBool,
				Default:     "false",
				Category:    coreif.CoreOptionCategoryVideo,
				PerGame:     true,
			},
			{
				Key:         "renderer",
				Label:       "Renderer",
				Description: "Render on the GPU through a graphics API, or in software",
				Type:        coreif.CoreOptionSelect,
				Default:     core.RendererNames()[0],
				Values:      core.RendererNames(),
				Category:    coreif.CoreOptionCategoryVideo,
			},
		},
		BIOSOptions: []coreif.BIOSOption{
			{
				Key:      "main_bios",
				Label:    "System BIOS",
				Required: false,
				Variants: []coreif.BIOSVariant{
					{
						Label:    "USA",
						SHA256:   "96e106f740ab448cf89f0dd49dfbac7fe5391cb6bd6e14ad5e3061c13330266f",
						Filename: "mpr-17933.bin",
					},
					{
						Label:    "Japan",
						SHA256:   "dcfef4b99605f872b6c3b6d05c045385cdea3d1b702906a0ed930df7bcb7deac",
						Filename: "sega_101.bin",
					},
				},
			},
		},
	}
}

// CreateEmulator creates a new Saturn emulator instance. Content is
// provided afterwards via SetDisc.
func (f *Factory) CreateEmulator() coreif.Emulator {
	return &emulator{emu: core.NewEmulator()}
}

// IP header field offsets within the sector-0 user data. Disc Format
// Standards (ST-040): raw 2352-byte sectors place user data at byte 16.
const (
	ipHardwareID  = 0x00 // 16 bytes, "SEGA SEGASATURN "
	ipProductNum  = 0x20 // 10 bytes, space padded
	ipDeviceInfo  = 0x38 // 8 bytes, "CD-n/m"
	ipGameTitle   = 0x60 // 112 bytes, space padded
	ipGameTitleSz = 0x70
)

// DiscInfo implements coreif.DiscIdentifier. It reads the IP header from
// sector 0 and returns disc-derived facts only: the product number
// (shared by every disc of a game), the disc number/total from the
// device-information field, and the game title. It contains no
// external-catalog (RDB) serial logic.
func (f *Factory) DiscInfo(disc coreif.DiscReader) (coreif.DiscInfo, bool) {
	data, err := disc.ReadSector(0)
	if err != nil || len(data) < 16+ipProductNum+10 {
		return coreif.DiscInfo{}, false
	}
	user := data[16:]
	if string(user[ipHardwareID:ipHardwareID+16]) != "SEGA SEGASATURN " {
		return coreif.DiscInfo{}, false
	}

	productNumber := strings.TrimRight(string(user[ipProductNum:ipProductNum+10]), " ")
	if productNumber == "" {
		return coreif.DiscInfo{}, false
	}

	info := coreif.DiscInfo{
		ProductNumber: productNumber,
		DiscNumber:    1,
		DiscTotal:     1,
	}

	if len(user) >= ipDeviceInfo+8 {
		if n, m, ok := parseDeviceInfo(string(user[ipDeviceInfo : ipDeviceInfo+8])); ok {
			info.DiscNumber = n
			info.DiscTotal = m
		}
	}
	if len(user) >= ipGameTitle+ipGameTitleSz {
		info.Title = strings.TrimSpace(string(user[ipGameTitle : ipGameTitle+ipGameTitleSz]))
	}
	return info, true
}

// parseDeviceInfo parses the IP device-information field ("CD-n/m",
// space padded) into a 1-based disc number and total. Returns ok=false
// when the field is absent or malformed; callers default to 1/1.
func parseDeviceInfo(field string) (disc int, total int, ok bool) {
	s := strings.TrimSpace(field)
	if !strings.HasPrefix(s, "CD-") {
		return 0, 0, false
	}
	s = s[len("CD-"):]
	slash := strings.IndexByte(s, '/')
	if slash <= 0 || slash == len(s)-1 {
		return 0, 0, false
	}
	n, err1 := strconv.Atoi(strings.TrimSpace(s[:slash]))
	m, err2 := strconv.Atoi(strings.TrimSpace(s[slash+1:]))
	if err1 != nil || err2 != nil || n < 1 || m < 1 || n > m {
		return 0, 0, false
	}
	return n, m, true
}

// emulator wraps *core.Emulator to satisfy coreif.Emulator.
type emulator struct {
	emu *core.Emulator
}

func (e *emulator) RunFrame()                           { e.emu.RunFrame() }
func (e *emulator) GetFramebuffer() []byte              { return e.emu.GetFramebuffer() }
func (e *emulator) GetFramebufferStride() int           { return e.emu.GetFramebufferStride() }
func (e *emulator) GetActiveHeight() int                { return e.emu.GetActiveHeight() }
func (e *emulator) GetAudioSamples() []int16            { return e.emu.GetAudioSamples() }
func (e *emulator) SetInput(player int, buttons uint32) { e.emu.SetInput(player, buttons) }
func (e *emulator) SetOption(key string, value string)  { e.emu.SetOption(key, value) }
func (e *emulator) SetRom(data []byte)                  {} // Saturn is disc-only
func (e *emulator) Close()                              { e.emu.Close() }

// SetAnalog implements coreif.AnalogInputReceiver. Stick 0 and the L / R
// trigger values (the order of SystemInfo.Analog.Triggers) drive the
// Multi Controller; stick 1 is not used.
func (e *emulator) SetAnalog(player int, state coreif.AnalogState) {
	s := state.Sticks[0]
	e.emu.SetAnalog(player, core.AnalogState{
		StickX:       s.X,
		StickY:       s.Y,
		StickPresent: s.Present,
		StickDpad:    state.StickDpad,
		TriggerL:     state.Triggers[0],
		TriggerR:     state.Triggers[1],
	})
}

// Start starts the core, which selects the renderer option's
// renderer after every option is applied, so it opens at the chosen
// upscale.
func (e *emulator) Start() { e.emu.Start() }

// RenderInfo implements coreif.RenderInfoProvider.
func (e *emulator) RenderInfo() coreif.RenderInfo {
	info := e.emu.RenderInfo()
	return coreif.RenderInfo{Backend: info.Backend, Device: info.Device, Scale: info.Scale}
}

// GameFrameCount implements coreif.RenderInfoProvider: the count of
// VDP1 frame buffer swaps, the frames the game has displayed.
func (e *emulator) GameFrameCount() uint64 { return e.emu.VDP1SwapCount() }

// StartProgress implements coreif.StatusProvider. Detail is passed
// through without a copy, since neither side modifies it.
func (e *emulator) StartProgress() coreif.Progress {
	p := e.emu.StartProgress()
	return coreif.Progress{Stage: p.Stage, Detail: p.Detail, Done: p.Done, Total: p.Total}
}

func (e *emulator) ReadMemory(addr uint32, buf []byte) uint32 {
	return e.emu.ReadMemory(addr, buf)
}

func (e *emulator) WriteMemory(addr uint32, data []byte) uint32 {
	return e.emu.WriteMemory(addr, data)
}

func (e *emulator) Regions() []coreif.BusRegion {
	regions := e.emu.Regions()
	out := make([]coreif.BusRegion, len(regions))
	for i, r := range regions {
		out[i] = coreif.BusRegion{
			Name:  r.Name,
			Start: r.Start,
			Size:  r.Size,
		}
	}
	return out
}

func (e *emulator) ReadMemoryFlat(off uint32, buf []byte) uint32 {
	return e.emu.ReadMemoryFlat(off, buf)
}

func (e *emulator) WriteMemoryFlat(off uint32, data []byte) uint32 {
	return e.emu.WriteMemoryFlat(off, data)
}

// Serialize implements coreif.SaveStater; the returned bytes are the
// complete state file, written to disk verbatim by the UI.
func (e *emulator) Serialize() ([]byte, error) {
	return e.emu.Serialize()
}

// Deserialize implements coreif.SaveStater, restoring from raw state
// file bytes.
func (e *emulator) Deserialize(data []byte) error {
	return e.emu.Deserialize(data)
}

func (e *emulator) SetDisc(disc coreif.DiscReader) {
	// coreif.DiscReader's method set is a superset of core.DiscReader
	// (both primitive: ReadSector/NumTracks/Track plus the index
	// accessors NumTrackIndexes/TrackIndex), so it is passed straight
	// through with no adapter type.
	e.emu.SetDisc(disc)
}

func (e *emulator) SetBIOS(key string, data []byte) error {
	return e.emu.SetBIOS(key, data)
}

func (e *emulator) GetTiming() coreif.Timing {
	t := e.emu.GetTiming()
	return coreif.Timing{FPS: t.FPS, Scanlines: t.Scanlines}
}

// HasSRAM implements coreif.BatterySaver. Every Saturn disc can write
// the 32 KB internal backup RAM and there is no per-disc battery flag,
// so the save area is always present.
func (e *emulator) HasSRAM() bool { return true }

// GetSRAM implements coreif.BatterySaver, returning a copy of the
// internal backup RAM for persistence.
func (e *emulator) GetSRAM() []byte { return e.emu.GetSRAM() }

// SetSRAM implements coreif.BatterySaver, restoring previously
// persisted internal backup RAM. Wrong-size input is ignored by the
// bus.
func (e *emulator) SetSRAM(data []byte) { e.emu.SetSRAM(data) }

// PixelAspectRatio implements coreif.AspectProvider. The Saturn's pixel
// aspect depends on the VDP2 horizontal resolution, so a static
// SystemInfo.PixelAspectRatio cannot be correct across mode switches.
func (e *emulator) PixelAspectRatio() float64 {
	return e.emu.PixelAspectRatio()
}
