// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package replay

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/user-none/erings/core"
)

// buttons returns a frame with only button input.
func buttons(p1, p2 uint32) Frame {
	return Frame{Buttons: [Players]uint32{p1, p2}}
}

func TestRecordFrameFirstAlwaysEmitted(t *testing.T) {
	r := NewRecorder()
	r.RecordFrame(buttons(0, 0))
	f := r.snapshot("")
	want := []InputEvent{{F: 0, P1: 0, P2: 0}}
	if !reflect.DeepEqual(f.Input, want) {
		t.Fatalf("input = %v, want %v", f.Input, want)
	}
	if f.Frames != 1 {
		t.Fatalf("frames = %d, want 1", f.Frames)
	}
}

func TestRecordFrameNoDuplicateEvents(t *testing.T) {
	r := NewRecorder()
	r.RecordFrame(buttons(0, 0))
	r.RecordFrame(buttons(0, 0))
	r.RecordFrame(buttons(0, 0))
	f := r.snapshot("")
	if len(f.Input) != 1 {
		t.Fatalf("events = %d, want 1", len(f.Input))
	}
	if f.Frames != 3 {
		t.Fatalf("frames = %d, want 3", f.Frames)
	}
}

func TestRecordFrameEmitsOnChange(t *testing.T) {
	r := NewRecorder()
	r.RecordFrame(buttons(0, 0))    // f0 baseline
	r.RecordFrame(buttons(0, 0))    // no change
	r.RecordFrame(buttons(4096, 0)) // f2 change on p1
	r.RecordFrame(buttons(4096, 0)) // no change
	r.RecordFrame(buttons(4096, 7)) // f4 change on p2
	f := r.snapshot("")
	want := []InputEvent{
		{F: 0, P1: 0, P2: 0},
		{F: 2, P1: 4096, P2: 0},
		{F: 4, P1: 4096, P2: 7},
	}
	if !reflect.DeepEqual(f.Input, want) {
		t.Fatalf("input = %v, want %v", f.Input, want)
	}
	if f.Frames != 5 {
		t.Fatalf("frames = %d, want 5", f.Frames)
	}
}

func TestRecordFrameAnalog(t *testing.T) {
	stick := core.AnalogState{StickX: 0.5, StickY: -0.25, StickPresent: true, StickDpad: 8, TriggerR: 0.75}
	r := NewRecorder()
	r.RecordFrame(buttons(0, 0))
	r.RecordFrame(Frame{Analog: [Players]core.AnalogState{stick}}) // f1 stick appears
	r.RecordFrame(Frame{Analog: [Players]core.AnalogState{stick}}) // no change
	// Without a stick the rest of the state is not recorded, so this
	// matches the zero state: f3 is the stick released.
	r.RecordFrame(Frame{Analog: [Players]core.AnalogState{{TriggerL: 1}}})
	r.RecordFrame(buttons(0, 0)) // no change
	f := r.snapshot("")
	want := []InputEvent{
		{F: 0},
		{F: 1, A1: &Analog{X: 0.5, Y: -0.25, Dpad: 8, R: 0.75}},
		{F: 3},
	}
	if !reflect.DeepEqual(f.Input, want) {
		t.Fatalf("input = %+v, want %+v", f.Input, want)
	}
}

func TestRecordFrameNonFinite(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	r := NewRecorder()
	r.RecordFrame(Frame{Analog: [Players]core.AnalogState{
		{StickX: nan, StickY: 0.5, StickPresent: true, TriggerL: inf, TriggerR: 0.5},
	}})
	r.RecordFrame(Frame{Analog: [Players]core.AnalogState{
		{StickX: nan, StickY: 0.5, StickPresent: true, TriggerL: inf, TriggerR: 0.5},
	}})
	f := r.snapshot("")
	want := []InputEvent{{F: 0, A1: &Analog{R: 0.5}}}
	if !reflect.DeepEqual(f.Input, want) {
		t.Fatalf("input = %+v, want %+v", f.Input, want)
	}
	if _, err := json.MarshalIndent(f, "", "  "); err != nil {
		t.Fatalf("encoding non-finite input: %v", err)
	}
}

// roundTrip encodes the recorder's file as Write does and decodes it as
// Load does, without touching the disk.
func roundTrip(t *testing.T, r *Recorder, discID string) *File {
	t.Helper()
	data, err := json.MarshalIndent(r.snapshot(discID), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return &f
}

func TestWriteLoadRoundTrip(t *testing.T) {
	// Values that need full float32 precision to reproduce exactly.
	a := core.AnalogState{
		StickX: 0.70710677, StickY: -0.1234567, StickPresent: true,
		StickDpad: 1<<0 | 1<<12, TriggerL: 0.33333334, TriggerR: 1,
	}
	r := NewRecorder()
	r.RecordFrame(Frame{Buttons: [Players]uint32{16, 0}, Analog: [Players]core.AnalogState{{}, a}})
	r.RecordFrame(buttons(0, 0))
	r.MarkScreenshot()

	f := roundTrip(t, r, "T-1234G")
	if f.Version != Version || f.DiscID != "T-1234G" || f.Frames != 2 {
		t.Fatalf("header = %d %q %d", f.Version, f.DiscID, f.Frames)
	}
	p := NewPlayer(f)
	fr, _ := p.Next()
	want := Frame{Buttons: [Players]uint32{16, 0}, Analog: [Players]core.AnalogState{{}, a}}
	if fr != want {
		t.Fatalf("frame 0 = %+v, want %+v", fr, want)
	}
	fr, _ = p.Next()
	if fr != (Frame{}) {
		t.Fatalf("frame 1 = %+v, want zero", fr)
	}
}

func TestLoadVersion1(t *testing.T) {
	data := `{"version": 1, "discId": "T-1234G", "frames": 2,
		"input": [{"f": 0, "p1": 4096, "p2": 0}], "screenshots": []}`
	f := &File{}
	if err := json.Unmarshal([]byte(data), f); err != nil {
		t.Fatal(err)
	}
	if !f.Supported() {
		t.Error("version 1 not supported")
	}
	fr, active := NewPlayer(f).Next()
	if !active || fr != buttons(4096, 0) {
		t.Fatalf("frame 0 = %+v active %v, want buttons only", fr, active)
	}
}

func TestSupported(t *testing.T) {
	for _, c := range []struct {
		version int
		want    bool
	}{{1, true}, {Version, true}, {Version + 1, false}} {
		if got := (&File{Version: c.version}).Supported(); got != c.want {
			t.Errorf("Supported(version %d) = %v, want %v", c.version, got, c.want)
		}
	}
}

func TestMarkScreenshotMarksLastCompletedFrame(t *testing.T) {
	r := NewRecorder()
	for i := 0; i < 3; i++ {
		r.RecordFrame(buttons(0, 0))
	}
	if got := r.MarkScreenshot(); got != 2 {
		t.Fatalf("MarkScreenshot = %d, want 2", got)
	}
}

func TestMarkScreenshotBeforeAnyFrame(t *testing.T) {
	r := NewRecorder()
	if got := r.MarkScreenshot(); got != 0 {
		t.Fatalf("MarkScreenshot = %d, want 0", got)
	}
	f := r.snapshot("")
	if !reflect.DeepEqual(f.Screenshots, []int{0}) {
		t.Fatalf("screenshots = %v, want [0]", f.Screenshots)
	}
}

func TestPlayerReproducesHeldState(t *testing.T) {
	stick := &Analog{X: -1, Y: 0, Dpad: 4}
	f := &File{
		Frames: 6,
		Input: []InputEvent{
			{F: 0, P1: 0, P2: 0},
			{F: 2, P1: 4096, P2: 0, A2: stick},
			{F: 4, P1: 4096, P2: 7},
		},
	}
	p := NewPlayer(f)
	held := core.AnalogState{StickX: -1, StickPresent: true, StickDpad: 4}
	want := []Frame{
		buttons(0, 0),
		buttons(0, 0),
		{Buttons: [Players]uint32{4096, 0}, Analog: [Players]core.AnalogState{{}, held}},
		{Buttons: [Players]uint32{4096, 0}, Analog: [Players]core.AnalogState{{}, held}},
		buttons(4096, 7),
		buttons(4096, 7),
	}
	for i := 0; i < f.Frames; i++ {
		fr, active := p.Next()
		if !active {
			t.Fatalf("frame %d: active = false, want true", i)
		}
		if fr != want[i] {
			t.Fatalf("frame %d: got %+v, want %+v", i, fr, want[i])
		}
	}
}

func TestPlayerInactiveAfterFrames(t *testing.T) {
	f := &File{
		Frames: 2,
		Input:  []InputEvent{{F: 0, P1: 4096, P2: 0, A1: &Analog{X: 1}}},
	}
	p := NewPlayer(f)
	p.Next()
	p.Next()
	fr, active := p.Next()
	if active || fr != (Frame{}) {
		t.Fatalf("after exhaustion: got %+v active=%v, want zero, false", fr, active)
	}
}

func TestPlayerShouldScreenshot(t *testing.T) {
	f := &File{
		Frames:      4,
		Input:       []InputEvent{{F: 0, P1: 0, P2: 0}},
		Screenshots: []int{1, 3},
	}
	p := NewPlayer(f)
	want := []bool{false, true, false, true}
	for i := 0; i < f.Frames; i++ {
		p.Next()
		if got := p.ShouldScreenshot(); got != want[i] {
			t.Fatalf("frame %d: ShouldScreenshot = %v, want %v", i, got, want[i])
		}
	}
}

func TestSnapshotFields(t *testing.T) {
	r := NewRecorder()
	r.RecordFrame(buttons(0, 0))
	r.RecordFrame(buttons(1, 0))
	r.MarkScreenshot()
	f := r.snapshot("T-1234G")
	want := File{
		Version: Version,
		DiscID:  "T-1234G",
		Frames:  2,
		Input: []InputEvent{
			{F: 0, P1: 0, P2: 0},
			{F: 1, P1: 1, P2: 0},
		},
		Screenshots: []int{1},
	}
	if !reflect.DeepEqual(f, want) {
		t.Fatalf("snapshot = %+v, want %+v", f, want)
	}
}
