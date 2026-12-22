// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package replay defines the on-disk format for recorded play sessions
// along with a recorder that captures per-frame controller input and
// screenshot markers and a player that reproduces them.
package replay

import (
	"encoding/json"
	"math"
	"os"
	"sync"

	"github.com/user-none/erings/core"
)

// Version is the replay file format version. Version 2 added analog
// input; a version 1 file has none and loads unchanged.
const Version = 2

// Players is the number of players a replay records.
const Players = 2

// Analog is one player's analog input in the file: the values passed to
// core.Emulator.SetAnalog with a stick present. A player that sends no
// analog input has no Analog in the event.
type Analog struct {
	X    float32 `json:"x"`
	Y    float32 `json:"y"`
	Dpad uint32  `json:"dpad,omitempty"`
	L    float32 `json:"l,omitempty"`
	R    float32 `json:"r,omitempty"`
}

// InputEvent is a controller-state change at a given frame. The state
// holds until the next event, so a held input is a single entry.
type InputEvent struct {
	F  int     `json:"f"`
	P1 uint32  `json:"p1"`
	P2 uint32  `json:"p2"`
	A1 *Analog `json:"a1,omitempty"`
	A2 *Analog `json:"a2,omitempty"`
}

// File is the full replay document.
type File struct {
	Version     int          `json:"version"`
	DiscID      string       `json:"discId"`
	Frames      int          `json:"frames"`
	Input       []InputEvent `json:"input"`
	Screenshots []int        `json:"screenshots"`
}

// Supported reports whether the file's format version is one this
// package reads: any version up to Version.
func (f *File) Supported() bool {
	return f.Version <= Version
}

// Frame is the input applied to one frame: each player's buttons, as
// passed to core.Emulator.SetInput, and analog state, as passed to
// core.Emulator.SetAnalog.
type Frame struct {
	Buttons [Players]uint32
	Analog  [Players]core.AnalogState
}

// toAnalog returns the file form of a player's analog state, nil when
// the player sends no stick. Without a stick the core ignores the rest
// of the state, so nothing else is recorded. JSON cannot hold NaN or
// infinity, so non-finite values are recorded as the core applies them:
// a non-finite stick axis centers the stick and a non-finite trigger
// is 0.
func toAnalog(s core.AnalogState) *Analog {
	if !s.StickPresent {
		return nil
	}
	a := &Analog{X: s.StickX, Y: s.StickY, Dpad: s.StickDpad, L: finite(s.TriggerL), R: finite(s.TriggerR)}
	if finite(a.X) != a.X || finite(a.Y) != a.Y {
		a.X, a.Y = 0, 0
	}
	return a
}

// finite returns v, or 0 when v is NaN or infinite.
func finite(v float32) float32 {
	f := float64(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return v
}

// coreAnalog returns the analog state for a player's file form; nil gives
// the zero state (no stick).
func coreAnalog(a *Analog) core.AnalogState {
	if a == nil {
		return core.AnalogState{}
	}
	return core.AnalogState{
		StickX: a.X, StickY: a.Y, StickPresent: true,
		StickDpad: a.Dpad, TriggerL: a.L, TriggerR: a.R,
	}
}

// normalize returns the frame as it is recorded: a player's analog state
// without a stick is the zero state.
func normalize(fr Frame) Frame {
	for i := range fr.Analog {
		fr.Analog[i] = coreAnalog(toAnalog(fr.Analog[i]))
	}
	return fr
}

// Recorder accumulates input change-events and screenshot markers while a
// session plays, then writes them to a replay file. All indices are frame
// counts, incremented once per recorded frame.
type Recorder struct {
	mu          sync.Mutex
	frame       int
	started     bool
	last        Frame
	input       []InputEvent
	screenshots []int
}

// NewRecorder returns an empty recorder positioned at frame 0.
func NewRecorder() *Recorder {
	return &Recorder{}
}

// RecordFrame records the input applied to the next frame and advances
// the frame counter. An event is appended only when the state differs
// from the previous frame, plus always on the first frame so the baseline
// state is captured at frame 0.
func (r *Recorder) RecordFrame(fr Frame) {
	fr = normalize(fr)
	r.mu.Lock()
	if !r.started || fr != r.last {
		r.input = append(r.input, InputEvent{
			F:  r.frame,
			P1: fr.Buttons[0],
			P2: fr.Buttons[1],
			A1: toAnalog(fr.Analog[0]),
			A2: toAnalog(fr.Analog[1]),
		})
		r.last = fr
		r.started = true
	}
	r.frame++
	r.mu.Unlock()
}

// MarkScreenshot marks the most-recently-completed frame as a screenshot
// point and returns its index. Before any frame has been recorded it marks
// frame 0.
func (r *Recorder) MarkScreenshot() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.frame - 1
	if f < 0 {
		f = 0
	}
	r.screenshots = append(r.screenshots, f)
	return f
}

// snapshot copies the current state into a File under the lock.
func (r *Recorder) snapshot(discID string) File {
	r.mu.Lock()
	defer r.mu.Unlock()
	return File{
		Version:     Version,
		DiscID:      discID,
		Frames:      r.frame,
		Input:       append([]InputEvent(nil), r.input...),
		Screenshots: append([]int(nil), r.screenshots...),
	}
}

// Write snapshots the recorder and writes it as indented JSON to path.
func (r *Recorder) Write(path, discID string) error {
	data, err := json.MarshalIndent(r.snapshot(discID), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// Load reads and parses a replay file from path.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// Player walks a File's input change-events one frame at a time. It
// reproduces the recorded controller state: each change-event applies at
// its frame and holds until the next one. Frames are produced in order
// from 0; the player stops contributing input once the recorded frame
// count is reached.
type Player struct {
	input       []InputEvent
	frames      int
	screenshots map[int]bool
	cursor      int
	frame       int
	cur         Frame
}

// NewPlayer returns a Player positioned at frame 0 for the given file.
func NewPlayer(f *File) *Player {
	shots := make(map[int]bool, len(f.Screenshots))
	for _, s := range f.Screenshots {
		shots[s] = true
	}
	return &Player{input: f.Input, frames: f.Frames, screenshots: shots}
}

// Frames returns the total number of recorded frames.
func (p *Player) Frames() int {
	return p.frames
}

// Next returns the recorded input for the next frame and advances the
// player. It must be called once per frame in order. active is false once
// the recorded frame count is exhausted, at which point the frame is zero
// and the caller should fall back to live input only.
func (p *Player) Next() (fr Frame, active bool) {
	if p.frame >= p.frames {
		return Frame{}, false
	}
	for p.cursor < len(p.input) && p.input[p.cursor].F <= p.frame {
		e := &p.input[p.cursor]
		p.cur = Frame{
			Buttons: [Players]uint32{e.P1, e.P2},
			Analog:  [Players]core.AnalogState{coreAnalog(e.A1), coreAnalog(e.A2)},
		}
		p.cursor++
	}
	p.frame++
	return p.cur, true
}

// ShouldScreenshot reports whether the frame most recently produced by Next
// is a marked screenshot point.
func (p *Player) ShouldScreenshot() bool {
	return p.screenshots[p.frame-1]
}
