// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package hostgpu_test

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/user-none/erings/internal/hostgpu"
	"github.com/user-none/erings/internal/hostgpu/devicetest"
)

// entryNames is n entry names, e0 to e(n-1).
func entryNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("e%d", i)
	}
	return names
}

// checkReports fails the test on a contract violation the recorder saw
// and on an Entries report other than one call with total and workers.
func checkReports(t *testing.T, r *devicetest.BuildRecorder, total, workers int) {
	t.Helper()
	for _, f := range r.Faults() {
		t.Error(f)
	}
	if calls, gotTotal, gotWorkers := r.EntriesReported(); calls != 1 || gotTotal != total || gotWorkers != workers {
		t.Errorf("Entries called %d times with total %d and %d workers, want once with %d and %d", calls, gotTotal, gotWorkers, total, workers)
	}
}

// TestBuildWorkers holds the worker count to one per CPU Go runs on,
// at most one per entry.
func TestBuildWorkers(t *testing.T) {
	procs := runtime.GOMAXPROCS(0)
	for _, c := range []struct{ n, want int }{{0, 0}, {1, 1}, {procs + 1, procs}} {
		if got := hostgpu.BuildWorkers(c.n); got != c.want {
			t.Errorf("BuildWorkers(%d) = %d, want %d", c.n, got, c.want)
		}
	}
}

// TestBuildEntriesOrder builds on one worker and checks the entries
// are started largest size first, entries of equal size in their
// order.
func TestBuildEntriesOrder(t *testing.T) {
	names := entryNames(5)
	r := &devicetest.BuildRecorder{}
	if err := hostgpu.BuildEntries(r, 1, names, []int{3, 9, 1, 9, 5}, func(w, i int) error { return nil }); err != nil {
		t.Fatal(err)
	}
	checkReports(t, r, 5, 1)
	if got, want := r.Started(), []string{"e1", "e3", "e4", "e0", "e2"}; !slices.Equal(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	if r.Finished() != 5 {
		t.Errorf("%d entries finished, want 5", r.Finished())
	}
}

// TestBuildEntriesAll builds many entries on several workers and
// checks each is built once, on a worker in range, with every started
// entry finished.
func TestBuildEntriesAll(t *testing.T) {
	const n, workers = 64, 4
	names := entryNames(n)
	sizes := make([]int, n)
	for i := range sizes {
		sizes[i] = i % 7
	}
	var built [n]atomic.Int32
	var badWorker atomic.Bool
	r := &devicetest.BuildRecorder{}
	err := hostgpu.BuildEntries(r, workers, names, sizes, func(w, i int) error {
		if w < 0 || w >= workers {
			badWorker.Store(true)
		}
		built[i].Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	checkReports(t, r, n, workers)
	if badWorker.Load() {
		t.Error("build called with a worker out of range")
	}
	for i := range built {
		if got := built[i].Load(); got != 1 {
			t.Errorf("entry %d built %d times, want once", i, got)
		}
	}
	if len(r.Started()) != n || r.Finished() != n {
		t.Errorf("%d entries started and %d finished, want %d of each", len(r.Started()), r.Finished(), n)
	}
}

// TestBuildEntriesStopsAfterError builds on one worker with the sizes
// in entry order, so the entries are taken in that order, and fails
// entry 2: its error is returned and no later entry is started.
func TestBuildEntriesStopsAfterError(t *testing.T) {
	names := entryNames(5)
	fail := errors.New("entry 2 failed")
	r := &devicetest.BuildRecorder{}
	err := hostgpu.BuildEntries(r, 1, names, []int{5, 4, 3, 2, 1}, func(w, i int) error {
		if i == 2 {
			return fail
		}
		return nil
	})
	if err != fail {
		t.Fatalf("error %v, want %v", err, fail)
	}
	checkReports(t, r, 5, 1)
	if got, want := r.Started(), []string{"e0", "e1", "e2"}; !slices.Equal(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	if r.Finished() != 3 {
		t.Errorf("%d entries finished, want 3", r.Finished())
	}
}

// TestBuildEntriesEarliestError fails two entries that build at once
// on two workers, the later entry taken first: the error returned is
// that of the earlier entry in names, not the first to fail.
func TestBuildEntriesEarliestError(t *testing.T) {
	names := entryNames(2)
	var both sync.WaitGroup
	both.Add(2)
	r := &devicetest.BuildRecorder{}
	err := hostgpu.BuildEntries(r, 2, names, []int{1, 2}, func(w, i int) error {
		both.Done()
		both.Wait()
		return fmt.Errorf("entry %d failed", i)
	})
	if err == nil || err.Error() != "entry 0 failed" {
		t.Fatalf("error %v, want entry 0's", err)
	}
	checkReports(t, r, 2, 2)
	if r.Finished() != 2 {
		t.Errorf("%d entries finished, want 2", r.Finished())
	}
}

// TestBuildEntriesPanic builds on one worker with entry 1 panicking:
// the panic is returned as entry 1's build fault, the entry is
// reported finished, and no later entry is started.
func TestBuildEntriesPanic(t *testing.T) {
	names := entryNames(3)
	r := &devicetest.BuildRecorder{}
	err := hostgpu.BuildEntries(r, 1, names, []int{3, 2, 1}, func(w, i int) error {
		if i == 1 {
			panic("boom")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "build fault: boom") {
		t.Fatalf("error %v, want the build fault", err)
	}
	checkReports(t, r, 3, 1)
	if got, want := r.Started(), []string{"e0", "e1"}; !slices.Equal(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	if r.Finished() != 2 {
		t.Errorf("%d entries finished, want 2", r.Finished())
	}
}
