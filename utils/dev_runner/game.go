// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"sync/atomic"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/user-none/eblitui/rumble"
	"github.com/user-none/erings/core"
	"github.com/user-none/erings/internal/debugserver"
	"github.com/user-none/erings/internal/replay"
)

type game struct {
	emu         *core.Emulator
	audioPlayer *audioPlayer
	fps         int // core frame rate (60 NTSC / 50 PAL), for pacing
	sharedInput *sharedInput
	sharedFB    *sharedFramebuffer
	control     *emuControl
	emuDone     chan struct{}
	keyMap      map[int]ebiten.Key
	padMap      map[int]ebiten.StandardGamepadButton
	offscreen   *ebiten.Image

	// padAssign maps players to gamepad indexes (from -p1-pad/-p2-pad).
	// lastPadLog holds the last printed pad-to-player mapping so
	// changes are logged once. Both are owned by the ebiten goroutine.
	padAssign  padAssignment
	lastPadLog string

	// analog (from -analog) sends each assigned pad's left stick and L/R
	// triggers as analog input instead of ORing the stick into the d-pad
	// bits. Read only by the ebiten goroutine.
	analog bool

	// paused, when true, makes emulationLoop skip RunFrame and queue
	// one frame of silence so the audio ring stays fed and oto does not
	// underrun.
	paused atomic.Bool

	// turbo is toggled from Update (ebiten goroutine) on key 7 and read
	// by the emulation loop, which then skips its pacing sleep and runs
	// frames as fast as the host manages. Emulated timing is untouched:
	// the frame keeps its nominal length, so in-game speed and the
	// reported fps stay as they are and only wall-clock time compresses.
	turbo atomic.Bool

	// frameTick advances on every emulationLoop iteration. The watchdog
	// goroutine reads it to detect a stalled emulation loop and dump
	// goroutine stacks so we can see exactly what is blocked.
	frameTick atomic.Uint64
	// stage tags the most recent point reached inside one iteration of
	// emulationLoop, so the watchdog can report which stage hung when
	// frameTick stops advancing. Updated with an atomic store of a small
	// integer enum (see stageName).
	stage atomic.Int32

	// histReq is set from Update (ebiten goroutine) on key 9 and
	// consumed in emulationLoop. It is the only histogram state shared
	// across goroutines; histActive and the maps below are owned solely
	// by the emulation goroutine. First press arms capture, second press
	// prints the top PCs and disarms. Repeatable.
	histReq    atomic.Bool
	histActive bool
	histMaster map[uint32]uint64
	histSlave  map[uint32]uint64

	// dumpReq is set from Update (ebiten goroutine) on key 8 and
	// consumed in emulationLoop between frames. The emulation goroutine
	// serializes the machine state and explodes it per chunk field into
	// a timestamped subdirectory under dumpDir.
	dumpReq atomic.Bool
	dumpDir string

	// traceReq is set from Update (ebiten goroutine) on key 6 and
	// consumed in emulationLoop between frames, toggling a runtime
	// execution trace (see trace.go). traceActive and traceFile are
	// owned solely by the emulation goroutine.
	traceReq    atomic.Bool
	traceActive bool
	traceFile   *os.File

	// recorder, when non-nil (-record given), captures per-frame input
	// and screenshot markers. It is written to disk on shutdown.
	// screenshotReq is set from Update (ebiten goroutine) on the space bar
	// and consumed in emulationLoop between frames to append a marker.
	recorder      *replay.Recorder
	screenshotReq atomic.Bool

	// debugServer, when non-nil (-debug-server given), is the debug
	// server. Its between-frames work runs through Service on the
	// emulation goroutine, so its state is emulation-owned.
	debugServer *debugserver.Server

	// emuFrame counts RunFrame calls. The debug server's watch lines
	// reference it. Owned by the emulation goroutine.
	emuFrame uint64

	// player, when non-nil (-replay given), feeds recorded input each
	// frame. Its input is OR'd with live input so the user can still
	// press buttons during playback. replayDone latches the one-time
	// "playback complete" message. Both are owned by the emulation
	// goroutine.
	player     *replay.Player
	replayDone bool

	// gpuFellBack records that the GPU renderer's runtime fallback to
	// software has been logged.
	gpuFellBack bool

	// rumbleEngine, when non-nil (-rumble given), is evaluated against
	// emulated memory after each frame on the emulation goroutine. Its
	// motor states cross to the ebiten goroutine through sharedMotors,
	// and rumbleActive tracks which players are vibrating so a player
	// that goes silent is stopped. rumbleActive is owned by the ebiten
	// goroutine.
	rumbleEngine *rumble.Engine
	sharedMotors *sharedMotors
	rumbleActive map[int]bool
}

func (g *game) Update() error {
	g.pollInputToShared()

	if g.rumbleEngine != nil {
		g.rumbleActive = fireMotorStates(g.sharedMotors.read(), g.rumbleActive, g.padAssign)
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyF11) {
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyDigit0) {
		g.paused.Store(!g.paused.Load())
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyDigit7) {
		on := !g.turbo.Load()
		g.turbo.Store(on)
		state := "disabled"
		if on {
			state = "enabled"
		}
		fmt.Printf("[TURBO] %s\n", state)
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyDigit9) {
		g.histReq.Store(true)
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyDigit6) {
		g.traceReq.Store(true)
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyDigit8) {
		g.dumpReq.Store(true)
	}

	// Space bar marks a screenshot point, only while recording.
	if g.recorder != nil && inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		g.screenshotReq.Store(true)
	}

	return nil
}

func (g *game) Layout(outsideWidth, outsideHeight int) (int, int) {
	m := ebiten.Monitor()
	s := 1.0
	if m != nil {
		s = m.DeviceScaleFactor()
	}
	return int(float64(outsideWidth) * s), int(float64(outsideHeight) * s)
}

func (g *game) close() {
	g.control.stop()

	// Close the audio player before waiting on emuDone so a writer blocked
	// inside ringBuffer.Write wakes up and the emulation goroutine can exit.
	if g.audioPlayer != nil {
		g.audioPlayer.close()
	}

	<-g.emuDone
	g.emu.Close()
}
