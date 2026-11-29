// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package adapter

import (
	"testing"

	"github.com/user-none/eblitui/coreif"
)

// TestExpandedColorOption checks the declared expanded color option: a
// per-game video switch, off by default, listed after mesh
// transparency, which the adapter passes through to the core without
// changing the reported scale.
func TestExpandedColorOption(t *testing.T) {
	opts := (&Factory{}).SystemInfo().CoreOptions
	idx, mesh := -1, -1
	for i := range opts {
		switch opts[i].Key {
		case "expanded_color":
			idx = i
		case "mesh_transparency":
			mesh = i
		}
	}
	if idx < 0 {
		t.Fatal("expanded_color option not declared")
	}
	if idx != mesh+1 {
		t.Fatalf("expanded_color at %d, mesh_transparency at %d", idx, mesh)
	}
	opt := &opts[idx]
	if opt.Type != coreif.CoreOptionBool {
		t.Fatalf("type %d", opt.Type)
	}
	if opt.Category != coreif.CoreOptionCategoryVideo {
		t.Fatalf("category %d", opt.Category)
	}
	if !opt.PerGame {
		t.Fatal("not per game")
	}
	if opt.Default != "false" {
		t.Fatalf("default %q", opt.Default)
	}

	e := (&Factory{}).CreateEmulator()
	defer e.Close()
	p := e.(coreif.RenderInfoProvider)
	e.SetOption("expanded_color", "true")
	if got := p.RenderInfo(); got != (coreif.RenderInfo{Backend: "Software", Scale: 1}) {
		t.Fatalf("render info with expanded color on %+v", got)
	}
	e.SetOption("expanded_color", "false")
	if got := p.RenderInfo(); got != (coreif.RenderInfo{Backend: "Software", Scale: 1}) {
		t.Fatalf("render info with expanded color off %+v", got)
	}
}
