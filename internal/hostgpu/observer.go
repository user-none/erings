// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package hostgpu

// BuildStage is a step of opening a device and building on it that
// has no per-entry breakdown.
type BuildStage int

const (
	StageDevice  BuildStage = iota // opening the device
	StagePrepare                   // compiling the sources to the IR and the backend's format
	StageLibrary                   // the driver compiling every entry in one call
)

// BuildObserver receives the progress of opening a device and
// building on it. Entries starts the per-entry step: total entries
// built by workers workers, numbered from 0. A worker reports
// EntryStarted before an entry and EntryFinished after it, whether
// the entry built or failed, and finishes one entry before it starts
// the next. EntryStarted and EntryFinished can be called from several
// goroutines at once.
type BuildObserver interface {
	Stage(s BuildStage)
	Entries(total, workers int)
	EntryStarted(worker int, name string)
	EntryFinished(worker int)
}

// noObserver is the observer of a build nobody watches.
type noObserver struct{}

func (noObserver) Stage(BuildStage)         {}
func (noObserver) Entries(int, int)         {}
func (noObserver) EntryStarted(int, string) {}
func (noObserver) EntryFinished(int)        {}

// Observed returns obs, or an observer that discards every report
// when obs is nil, so a build never checks for nil.
func Observed(obs BuildObserver) BuildObserver {
	if obs == nil {
		return noObserver{}
	}
	return obs
}
