// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package devicetest

import (
	"slices"
	"sync"
	"testing"

	"github.com/user-none/erings/internal/hostgpu"
	"github.com/user-none/erings/internal/hostgpu/conformance"
)

// BuildRecorder is a BuildObserver that keeps what a build reported
// and the contract violations it saw: a worker out of the range
// Entries gave, an entry started on a worker still building another,
// and an entry finished on a worker building none. The zero value is
// ready to use. Its accessors are read after the build returns.
type BuildRecorder struct {
	mu       sync.Mutex
	stages   []hostgpu.BuildStage
	entries  int // Entries calls
	total    int
	workers  int
	running  []string // the entry each worker is building
	started  []string // the entries started, in order
	finished int
	faults   []string
}

func (r *BuildRecorder) Stage(s hostgpu.BuildStage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stages = append(r.stages, s)
}

func (r *BuildRecorder) Entries(total, workers int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries++
	r.total, r.workers = total, workers
	r.running = make([]string, workers)
}

func (r *BuildRecorder) EntryStarted(worker int, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case worker < 0 || worker >= len(r.running):
		r.faults = append(r.faults, "EntryStarted on worker out of range: "+name)
	case r.running[worker] != "":
		r.faults = append(r.faults, "EntryStarted "+name+" while the worker builds "+r.running[worker])
	default:
		r.running[worker] = name
	}
	r.started = append(r.started, name)
}

func (r *BuildRecorder) EntryFinished(worker int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case worker < 0 || worker >= len(r.running):
		r.faults = append(r.faults, "EntryFinished on worker out of range")
	case r.running[worker] == "":
		r.faults = append(r.faults, "EntryFinished on a worker building nothing")
	default:
		r.running[worker] = ""
	}
	r.finished++
}

// EntriesReported is the number of Entries calls and the total and
// workers of the last.
func (r *BuildRecorder) EntriesReported() (calls, total, workers int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.entries, r.total, r.workers
}

// Started is the entries started, in the order they were started.
func (r *BuildRecorder) Started() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.started)
}

// Finished is the number of EntryFinished calls.
func (r *BuildRecorder) Finished() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.finished
}

// Faults is the contract violations seen.
func (r *BuildRecorder) Faults() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.faults)
}

// BuildReports builds the conformance sources on the device with an
// observer and checks the per-entry reports: one Entries call with
// the entry count and at least one worker, one EntryStarted per entry
// on a worker in range that is not already building, and an
// EntryFinished for each. It returns the stages the build reported,
// in order, for the backend's own check.
func BuildReports(t *testing.T, dev hostgpu.Device) []hostgpu.BuildStage {
	t.Helper()
	parent, sub := conformance.AllSources()
	r := &BuildRecorder{}
	if _, err := hostgpu.Build(dev, r, parent, sub); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.faults {
		t.Error(f)
	}
	if r.entries != 1 || r.total != len(sub.Entries) || r.workers < 1 {
		t.Errorf("Entries called %d times, last with total %d and %d workers; want once with total %d and at least one worker",
			r.entries, r.total, r.workers, len(sub.Entries))
	}
	for _, name := range sub.Entries {
		if n := countOf(r.started, name); n != 1 {
			t.Errorf("entry %s started %d times, want once", name, n)
		}
	}
	if r.finished != len(sub.Entries) {
		t.Errorf("%d entries finished, want %d", r.finished, len(sub.Entries))
	}
	return r.stages
}

// countOf is the number of times name appears in names.
func countOf(names []string, name string) int {
	n := 0
	for _, s := range names {
		if s == name {
			n++
		}
	}
	return n
}
