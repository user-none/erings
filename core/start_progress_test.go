// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/user-none/erings/internal/hostgpu"
)

// TestStartProgressSequence feeds a device open, the prepare stage and
// a two-worker entry step through startProgress and checks the status
// published after each event.
func TestStartProgressSequence(t *testing.T) {
	p := &startProgress{}
	if got := p.status(); !reflect.DeepEqual(got, Progress{}) {
		t.Fatalf("before any event: %+v, want the zero status", got)
	}
	p.setBackend("Vulkan")
	steps := []struct {
		event func()
		want  Progress
	}{
		{func() { p.Stage(hostgpu.StageDevice) }, Progress{Stage: "Opening Vulkan device"}},
		{func() { p.Stage(hostgpu.StagePrepare) }, Progress{Stage: "Preparing shaders"}},
		{func() { p.Stage(hostgpu.StageLibrary) }, Progress{Stage: "Compiling Vulkan shader library"}},
		{func() { p.Entries(3, 2) }, Progress{Stage: "Compiling Vulkan shaders", Total: 3}},
		{func() { p.EntryStarted(0, "A") }, Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"A"}, Total: 3}},
		{func() { p.EntryStarted(1, "B") }, Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"A", "B"}, Total: 3}},
		{func() { p.EntryFinished(0) }, Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"B"}, Done: 1, Total: 3}},
		{func() { p.EntryStarted(0, "C") }, Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"C", "B"}, Done: 1, Total: 3}},
		{func() { p.EntryFinished(1) }, Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"C"}, Done: 2, Total: 3}},
		{func() { p.EntryFinished(0) }, Progress{Stage: "Compiling Vulkan shaders", Done: 3, Total: 3}},
		{p.creatingRenderer, Progress{Stage: "Creating Vulkan renderer"}},
		{p.reset, Progress{}},
	}
	for i, s := range steps {
		s.event()
		if got := p.status(); !reflect.DeepEqual(got, s.want) {
			t.Errorf("step %d: %+v, want %+v", i, got, s.want)
		}
	}
}

// TestStartProgressSlotsKeepPosition checks a name stays on its
// worker's position while another worker's entries start and finish:
// worker 2's name is always last, and worker 0's first while it runs.
func TestStartProgressSlotsKeepPosition(t *testing.T) {
	p := &startProgress{}
	p.Entries(10, 3)
	p.EntryStarted(0, "First")
	p.EntryStarted(2, "Last")
	for i := 0; i < 3; i++ {
		p.EntryStarted(1, fmt.Sprintf("Middle%d", i))
		want := []string{"First", fmt.Sprintf("Middle%d", i), "Last"}
		if got := p.status().Detail; !reflect.DeepEqual(got, want) {
			t.Fatalf("worker 1 entry %d: detail %v, want %v", i, got, want)
		}
		p.EntryFinished(1)
		want = []string{"First", "Last"}
		if got := p.status().Detail; !reflect.DeepEqual(got, want) {
			t.Fatalf("worker 1 idle after entry %d: detail %v, want %v", i, got, want)
		}
	}
}

// TestStartProgressSnapshotUnchanged checks a status read before later
// events keeps its detail: each publish builds a slice of its own.
func TestStartProgressSnapshotUnchanged(t *testing.T) {
	p := &startProgress{}
	p.Entries(2, 2)
	p.EntryStarted(0, "A")
	p.EntryStarted(1, "B")
	before := p.status()
	p.EntryFinished(0)
	p.EntryStarted(0, "C")
	p.reset()
	if want := []string{"A", "B"}; !reflect.DeepEqual(before.Detail, want) {
		t.Errorf("earlier detail became %v, want %v", before.Detail, want)
	}
}

// TestStartProgressStageTexts checks the stage texts carry the backend
// name setBackend gave, and a later name replaces it.
func TestStartProgressStageTexts(t *testing.T) {
	p := &startProgress{}
	for _, name := range []string{"Vulkan", "Direct3D 12", "Metal"} {
		p.setBackend(name)
		p.Stage(hostgpu.StageDevice)
		if got, want := p.status().Stage, "Opening "+name+" device"; got != want {
			t.Errorf("device stage %q, want %q", got, want)
		}
		p.Stage(hostgpu.StageLibrary)
		if got, want := p.status().Stage, "Compiling "+name+" shader library"; got != want {
			t.Errorf("library stage %q, want %q", got, want)
		}
		p.Entries(1, 1)
		if got, want := p.status().Stage, "Compiling "+name+" shaders"; got != want {
			t.Errorf("entry stage %q, want %q", got, want)
		}
		p.creatingRenderer()
		if got, want := p.status().Stage, "Creating "+name+" renderer"; got != want {
			t.Errorf("renderer stage %q, want %q", got, want)
		}
	}
}

// TestStartProgressNil checks a nil startProgress gives a build a nil
// observer, not a typed nil, and its backend and renderer step calls
// do nothing.
func TestStartProgressNil(t *testing.T) {
	var p *startProgress
	if obs := p.observer(); obs != nil {
		t.Errorf("observer of a nil startProgress is %#v, want nil", obs)
	}
	p.setBackend("Vulkan")
	p.creatingRenderer()
}

// TestStartProgressReset checks reset publishes the zero status from the
// middle of an entry step, and a stage after it starts with no count
// or detail.
func TestStartProgressReset(t *testing.T) {
	p := &startProgress{}
	p.setBackend("Vulkan")
	p.Entries(5, 2)
	p.EntryStarted(0, "A")
	p.EntryFinished(0)
	p.EntryStarted(1, "B")
	p.reset()
	if got := p.status(); !reflect.DeepEqual(got, Progress{}) {
		t.Fatalf("after reset: %+v, want the zero status", got)
	}
	p.Stage(hostgpu.StagePrepare)
	if got, want := p.status(), (Progress{Stage: "Preparing shaders"}); !reflect.DeepEqual(got, want) {
		t.Errorf("stage after reset: %+v, want %+v", got, want)
	}
}

// TestStartProgressConcurrent has several workers start and finish
// entries at once while a reader loads the status, and checks the
// count reaches the total with every slot empty. Run with -race.
func TestStartProgressConcurrent(t *testing.T) {
	const workers, perWorker = 8, 50
	p := &startProgress{}
	p.Entries(workers*perWorker, workers)
	stop := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			select {
			case <-stop:
				return
			default:
				s := p.status()
				if len(s.Detail) > workers || s.Done > s.Total {
					t.Errorf("status out of range: %+v", s)
					return
				}
			}
		}
	}()
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				p.EntryStarted(w, fmt.Sprintf("W%dE%d", w, i))
				p.EntryFinished(w)
			}
		}(w)
	}
	wg.Wait()
	close(stop)
	<-readerDone
	got := p.status()
	if got.Done != workers*perWorker || got.Total != workers*perWorker || len(got.Detail) != 0 {
		t.Errorf("after every entry: %+v, want done and total %d with no detail", got, workers*perWorker)
	}
}

// TestStartProgressBeforeStart checks a new emulator reports the zero
// progress before Start.
func TestStartProgressBeforeStart(t *testing.T) {
	e := NewEmulator()
	defer e.Close()
	if got := e.StartProgress(); !reflect.DeepEqual(got, Progress{}) {
		t.Errorf("before Start: %+v, want the zero status", got)
	}
}
