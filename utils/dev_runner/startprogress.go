// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/user-none/erings/core"
)

// startProgressPoll is how often the start progress is read while
// Start runs.
const startProgressPoll = 100 * time.Millisecond

// printStartStage prints a startup step of dev_runner's own as a
// [START] line, before the step runs.
func printStartStage(stage string) {
	fmt.Println("[START] " + stage)
}

// startProgressLine is the line to print for the current start
// progress given the last one printed, and whether there is one: none
// when the progress is unchanged or has no stage. The line is the
// stage, then "Done / Total" when the stage is counted, then the
// detail items.
func startProgressLine(last, cur core.Progress) (string, bool) {
	if cur.Stage == "" {
		return "", false
	}
	if cur.Stage == last.Stage && cur.Done == last.Done && cur.Total == last.Total && slices.Equal(cur.Detail, last.Detail) {
		return "", false
	}
	var b strings.Builder
	b.WriteString("[START] ")
	b.WriteString(cur.Stage)
	if cur.Total > 0 {
		fmt.Fprintf(&b, " %d / %d", cur.Done, cur.Total)
	}
	if len(cur.Detail) > 0 {
		b.WriteString(": ")
		b.WriteString(strings.Join(cur.Detail, ", "))
	}
	return b.String(), true
}

// watchStartProgress reads the emulator's start progress every
// startProgressPoll and prints it when it differs from the last line
// printed, until the returned stop is called. A change that starts and
// ends between two reads is not printed. stop returns once the watcher
// has exited, so nothing is printed after it.
func watchStartProgress(emu *core.Emulator) (stop func()) {
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		ticker := time.NewTicker(startProgressPoll)
		defer ticker.Stop()
		var last core.Progress
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				cur := emu.StartProgress()
				if line, ok := startProgressLine(last, cur); ok {
					fmt.Println(line)
				}
				last = cur
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}
