// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"sync"
	"sync/atomic"

	"github.com/user-none/erings/internal/hostgpu"
)

// Progress is what the emulator is doing during a step it reports.
type Progress struct {
	Stage  string   // the step in progress; empty when none
	Detail []string // the step's items in progress, one per line; nil for none
	Done   int      // the step's items finished
	Total  int      // the step's items; 0 when the step is not counted
}

// startProgress is the emulator's progress while Start runs. It
// receives a GPU build's progress as a hostgpu.BuildObserver and
// publishes each change as a new Progress that is never modified
// after, so a reader on another goroutine loads it without a lock.
type startProgress struct {
	mu      sync.Mutex
	backend string   // the backend name the stage texts use
	stage   string   // the stage text
	done    int      // the entries finished
	total   int      // the entries; 0 outside the entry step
	slots   []string // the entry each worker is building; empty when none

	published atomic.Pointer[Progress]
}

// status returns the last published progress, the zero progress
// before the first publish.
func (p *startProgress) status() Progress {
	if s := p.published.Load(); s != nil {
		return *s
	}
	return Progress{}
}

// setBackend sets the backend name the stage texts use. A nil p does
// nothing.
func (p *startProgress) setBackend(name string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.backend = name
	p.mu.Unlock()
}

// observer returns p as a build's observer, or nil for a nil p: a nil
// *startProgress in the interface would not be a nil observer.
func (p *startProgress) observer() hostgpu.BuildObserver {
	if p == nil {
		return nil
	}
	return p
}

// creatingRenderer starts the step that makes the renderer on the
// built device, after the build's last step. A nil p does nothing.
func (p *startProgress) creatingRenderer() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = "Creating " + p.backend + " renderer"
	p.done, p.total, p.slots = 0, 0, nil
	p.publish()
}

// reset clears the progress and publishes the zero progress.
func (p *startProgress) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage, p.done, p.total, p.slots = "", 0, 0, nil
	p.publish()
}

// Stage starts a step that has no per-entry breakdown.
func (p *startProgress) Stage(s hostgpu.BuildStage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch s {
	case hostgpu.StageDevice:
		p.stage = "Opening " + p.backend + " device"
	case hostgpu.StagePrepare:
		p.stage = "Preparing shaders"
	case hostgpu.StageLibrary:
		p.stage = "Compiling " + p.backend + " shader library"
	}
	p.done, p.total, p.slots = 0, 0, nil
	p.publish()
}

// Entries starts the per-entry step with one empty slot per worker.
func (p *startProgress) Entries(total, workers int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage = "Compiling " + p.backend + " shaders"
	p.done, p.total, p.slots = 0, total, make([]string, workers)
	p.publish()
}

// EntryStarted shows the entry on its worker's slot.
func (p *startProgress) EntryStarted(worker int, name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots[worker] = name
	p.publish()
}

// EntryFinished clears the worker's slot and counts the entry.
func (p *startProgress) EntryFinished(worker int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots[worker] = ""
	p.done++
	p.publish()
}

// publish stores a new progress built from the state: the detail
// holds the non-empty slots in worker order, in a slice of its own.
// The caller holds mu.
func (p *startProgress) publish() {
	var detail []string
	for _, name := range p.slots {
		if name != "" {
			detail = append(detail, name)
		}
	}
	p.published.Store(&Progress{Stage: p.stage, Detail: detail, Done: p.done, Total: p.total})
}
