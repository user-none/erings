// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package hostgpu

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// BuildWorkers is the number of goroutines a backend builds n entries
// on with BuildEntries: one per CPU Go runs on, at most one per entry.
func BuildWorkers(n int) int {
	return min(runtime.GOMAXPROCS(0), n)
}

// BuildEntries builds the entries named in names on workers
// goroutines, numbered from 0, so a driver compiles separate entries
// on separate cores. build(w, i) builds entry i on worker w. A backend
// keeps its per-worker create values by w and stores entry i's result
// by i. The workers take the entries largest size first, sizes giving
// each entry's size in the backend's format, so a large entry is not
// left to compile alone at the end. Entries of equal size keep their
// order.
//
// Each worker reports its entries to obs under its own number, and
// finishes one entry before it starts the next. A runtime fault in
// build is that entry's error, in the form Build gives one, since
// Build's own recovery does not reach a worker goroutine. After an
// entry fails no worker takes another, and the entries already
// building finish. BuildEntries returns once every worker has
// stopped, with the error of the failed entry earliest in names, or
// nil.
func BuildEntries(obs BuildObserver, workers int, names []string, sizes []int, build func(w, i int) error) error {
	n := len(names)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(sizes[b], sizes[a])
	})
	obs.Entries(n, workers)
	// Each entry's error is written only by the worker building it,
	// and read after the wait.
	errs := make([]error, n)
	var next atomic.Int64
	var stop atomic.Bool
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for !stop.Load() {
				k := int(next.Add(1) - 1)
				if k >= n {
					return
				}
				i := order[k]
				if errs[i] = buildEntry(obs, w, i, names[i], build); errs[i] != nil {
					stop.Store(true)
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// buildEntry builds entry i on worker w between its EntryStarted and
// EntryFinished reports, a runtime fault in build being its error.
func buildEntry(obs BuildObserver, w, i int, name string, build func(w, i int) error) (err error) {
	obs.EntryStarted(w, name)
	defer obs.EntryFinished(w)
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("build fault: %v", r)
		}
	}()
	return build(w, i)
}
