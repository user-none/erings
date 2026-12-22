// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/user-none/erings/internal/replay"
)

// Timer-pacing controller gains. The producer runs on an absolute-deadline
// timer at the nominal frame interval; a slow proportional controller nudges
// that interval from the low-passed ring fill so long-term production stays
// locked to the audio device's consumption rate without drift. Gains are
// small and the fill is low-passed so the controller tracks only the long-term
// rate and ignores oto's per-burst fill oscillation.
const (
	pacingFillAlpha = 0.05 // low-pass coefficient on ring fill (~20-frame smoothing)
	pacingGain      = 0.05 // proportional gain on normalized fill error
	pacingMaxAdjust = 0.02 // clamp the interval to +/-2% of nominal
)

const (
	stageIdle int32 = iota
	stagePacing
	stageRunFrame
	stageQueueAudio
	stageUpdateFB
)

func stageName(s int32) string {
	switch s {
	case stageIdle:
		return "idle (between iterations)"
	case stagePacing:
		return "pacing sleep"
	case stageRunFrame:
		return "RunFrame"
	case stageQueueAudio:
		return "queueSamples"
	case stageUpdateFB:
		return "sharedFB.update"
	}
	return "?"
}

func (g *game) emulationLoop() {
	defer close(g.emuDone)

	frameCount := 0
	fpsStart := time.Now()
	swapCountStart := uint64(0)

	// Per-window RunFrame compute-time stats (wall time of RunFrame only,
	// excludes the audio-pacing wait).
	frameTimeMin := time.Duration(math.MaxInt64)
	frameTimeMax := time.Duration(0)
	frameTimeSum := time.Duration(0)
	frameTimeCount := 0

	// Timer pacing. Frames run on an absolute-deadline schedule at the
	// nominal frame interval; a slow proportional controller nudges the
	// interval from ring fill so long-term production locks to the audio
	// device's consumption rate.
	bytesPerFrame := int(math.Round(float64(audioSampleRate) * 4 / float64(g.fps)))
	baseInterval := float64(time.Second) / float64(g.fps)
	frameInterval := baseInterval
	pacingTarget := float64(ringBufferFrames*bytesPerFrame) / 2
	smoothFill := pacingTarget
	nextDeadline := time.Now()

	for {
		if !g.control.shouldRun() {
			return
		}

		g.stage.Store(stageIdle)
		g.frameTick.Add(1)

		// Pace to the next absolute deadline. Absolute deadlines (not
		// Sleep(interval)) keep per-sleep jitter from accumulating into rate
		// drift: N frames span exactly N intervals regardless of individual
		// sleep overshoot. Shutdown is handled by the shouldRun check above -
		// the sleep is bounded by one interval, so a stopped loop exits
		// within a frame.
		turbo := g.turbo.Load()

		g.stage.Store(stagePacing)
		nextDeadline = nextDeadline.Add(time.Duration(frameInterval))
		if turbo {
			// Turbo: run the next frame immediately. The deadline is
			// reset so releasing the key resumes pacing from now
			// instead of sleeping off the accumulated debt.
			nextDeadline = time.Now()
		} else if d := time.Until(nextDeadline); d > 0 {
			time.Sleep(d)
		} else if d < -time.Duration(baseInterval) {
			// Fell more than a full frame behind (e.g. a long RunFrame).
			// Resync so we don't spiral trying to catch up.
			nextDeadline = time.Now()
		}

		buttons, analog := g.sharedInput.read()
		for player := 0; player < maxPlayers; player++ {
			g.emu.SetInput(player, buttons[player])
			g.emu.SetAnalog(player, analog[player])
		}

		// A pending debug-server frame step runs frames while the pause
		// flag stays set.
		paused := g.paused.Load()
		if paused && g.debugServer != nil && g.debugServer.TakeStep() {
			paused = false
		}

		if paused {
			g.stage.Store(stageQueueAudio)
			if !turbo {
				g.audioPlayer.queueSamples(nil)
			}
			// Silence the motors while paused. The engine is not
			// evaluated, so nothing else clears a held level.
			if g.rumbleEngine != nil {
				g.sharedMotors.set(nil)
			}
		} else {
			// Mix recorded replay input with the live input read above,
			// then re-apply, so the user can still press buttons during
			// playback: buttons are ORed, and a player's recorded analog
			// state replaces the live one when it has a stick. Advancing
			// the player here, in the non-paused branch, keeps it aligned
			// with the RunFrame count the file was recorded against.
			if g.player != nil {
				if rec, active := g.player.Next(); active {
					for player := 0; player < maxPlayers; player++ {
						buttons[player] |= rec.Buttons[player]
						if rec.Analog[player].StickPresent {
							analog[player] = rec.Analog[player]
						}
						g.emu.SetInput(player, buttons[player])
						g.emu.SetAnalog(player, analog[player])
					}
				} else if !g.replayDone {
					g.replayDone = true
					fmt.Printf("[REPLAY] playback complete (%d frames)\n", g.player.Frames())
				}
			}

			g.stage.Store(stageRunFrame)
			runStart := time.Now()
			g.emu.RunFrame()
			runDur := time.Since(runStart)
			g.emuFrame++
			if err := g.emu.GPUError(); err != nil && !g.gpuFellBack {
				g.gpuFellBack = true
				fmt.Printf("[RENDER] frame %d: GPU renderer failed, now software: %v\n", g.emuFrame, err)
			}

			// Record the input applied to this frame. buttons and analog
			// are the snapshot read above and fed to SetInput and
			// SetAnalog, so they are exactly this frame's input. Recording
			// only here (non-paused) keeps the recorded timeline a pure
			// RunFrame count.
			if g.recorder != nil {
				g.recorder.RecordFrame(replay.Frame{Buttons: buttons, Analog: analog})
			}
			if runDur < frameTimeMin {
				frameTimeMin = runDur
			}
			if runDur > frameTimeMax {
				frameTimeMax = runDur
			}
			frameTimeSum += runDur
			frameTimeCount++

			// Turbo drops the frame's audio. Queuing it would block in
			// the ring's full-wait, which is what paces production to
			// the audio device and would hold turbo at normal speed.
			g.stage.Store(stageQueueAudio)
			if turbo {
				g.emu.GetAudioSamples()
			} else {
				g.audioPlayer.queueSamples(g.emu.GetAudioSamples())
			}

			// Rumble evaluation reads emulated memory, so it runs here
			// between frames with the emulation threads parked. The
			// ebiten goroutine picks the states up on its next Update.
			if g.rumbleEngine != nil {
				g.sharedMotors.set(g.rumbleEngine.Evaluate(g.emu, time.Now()))
			}
		}

		g.stage.Store(stageUpdateFB)
		g.sharedFB.update(
			g.emu.GetFramebuffer(),
			g.emu.GetFramebufferStride(),
			g.emu.GetActiveHeight(),
		)

		// Slow proportional pacing feedback. Low-pass the ring fill, then
		// nudge the frame interval from the normalized fill error: a fuller-
		// than-target ring means we are producing faster than the device
		// consumes, so lengthen the interval (and vice versa). The low-pass
		// plus small clamped gain make the controller track only the long-term
		// rate and ignore oto's per-burst fill swing.
		// Turbo starves the ring by design, so its fill says nothing
		// about the production rate. Hold the controller and re-seed the
		// filter at the target so pacing resumes cleanly on exit.
		if turbo {
			smoothFill = pacingTarget
			frameInterval = baseInterval
		} else if g.audioPlayer != nil {
			fill := float64(g.audioPlayer.buffered())
			smoothFill += (fill - smoothFill) * pacingFillAlpha
			adjust := pacingGain * (smoothFill - pacingTarget) / pacingTarget
			if adjust > pacingMaxAdjust {
				adjust = pacingMaxAdjust
			} else if adjust < -pacingMaxAdjust {
				adjust = -pacingMaxAdjust
			}
			frameInterval = baseInterval * (1 + adjust)
		}

		g.serviceRequests()

		frameCount++
		if frameCount%g.fps == 0 {
			fpsElapsed := time.Since(fpsStart)
			fps := float64(g.fps) / fpsElapsed.Seconds()
			// Game fps = how many times VDP1 actually swapped its
			// framebuffer over the same window. Games that run their
			// internal logic at half rate (or that fail to advance
			// because of a bug) will show a lower game fps even when
			// the emulator fps is full speed.
			swapCountNow := g.emu.VDP1SwapCount()
			gameFPS := float64(swapCountNow-swapCountStart) / fpsElapsed.Seconds()

			// RunFrame compute time over the window, in milliseconds.
			var fmin, fmax, favg float64
			if frameTimeCount > 0 {
				fmin = float64(frameTimeMin.Microseconds()) / 1000.0
				fmax = float64(frameTimeMax.Microseconds()) / 1000.0
				favg = float64(frameTimeSum.Microseconds()) / 1000.0 / float64(frameTimeCount)
			}
			fmt.Printf("frame %d  fps %.2f  game_fps %.2f | fmin %.3f, fmax %.3f, favg %.3f ms\n",
				frameCount, fps, gameFPS, fmin, fmax, favg)

			fpsStart = time.Now()
			swapCountStart = swapCountNow
			frameTimeMin = time.Duration(math.MaxInt64)
			frameTimeMax = 0
			frameTimeSum = 0
			frameTimeCount = 0
		}
	}
}

// serviceRequests consumes the request flags set on other goroutines. It
// runs between frames on the emulation goroutine, so every handler sees
// stable core state. All between-frames work is added here, not inline in
// emulationLoop.
func (g *game) serviceRequests() {
	g.serviceHistRequest()
	g.serviceScreenshotRequest()
	g.serviceDumpRequest()
	g.serviceTraceRequest()
	if g.debugServer != nil {
		g.debugServer.Service(g.emuFrame)
	}
}

type emuControl struct {
	mu      sync.Mutex
	running bool
	stopReq bool
}

func newEmuControl() *emuControl {
	return &emuControl{running: true}
}

func (ec *emuControl) shouldRun() bool {
	ec.mu.Lock()
	r := ec.running && !ec.stopReq
	ec.mu.Unlock()
	return r
}

func (ec *emuControl) stop() {
	ec.mu.Lock()
	ec.running = false
	ec.stopReq = true
	ec.mu.Unlock()
}
