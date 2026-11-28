// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/user-none/erings/core"
)

// TestStartProgressLine checks the line printed for each progress and
// that an unchanged progress or an empty stage prints nothing.
func TestStartProgressLine(t *testing.T) {
	counted := core.Progress{Stage: "Compiling Vulkan shaders", Detail: []string{"GenerateTag", "Resolve"}, Done: 3, Total: 23}
	tests := []struct {
		name     string
		last     core.Progress
		cur      core.Progress
		want     string
		wantLine bool
	}{
		{"stage only", core.Progress{}, core.Progress{Stage: "Opening Vulkan device"}, "[START] Opening Vulkan device", true},
		{"stage with count", core.Progress{}, core.Progress{Stage: "Compiling Vulkan shaders", Total: 23}, "[START] Compiling Vulkan shaders 0 / 23", true},
		{"count and detail", core.Progress{}, counted, "[START] Compiling Vulkan shaders 3 / 23: GenerateTag, Resolve", true},
		{"detail changed", counted, core.Progress{Stage: counted.Stage, Detail: []string{"Resolve"}, Done: 4, Total: 23}, "[START] Compiling Vulkan shaders 4 / 23: Resolve", true},
		{"no change", counted, core.Progress{Stage: counted.Stage, Detail: []string{"GenerateTag", "Resolve"}, Done: 3, Total: 23}, "", false},
		{"empty stage", counted, core.Progress{}, "", false},
	}
	for _, tt := range tests {
		got, ok := startProgressLine(tt.last, tt.cur)
		if got != tt.want || ok != tt.wantLine {
			t.Errorf("%s: (%q, %v), want (%q, %v)", tt.name, got, ok, tt.want, tt.wantLine)
		}
	}
}
