// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package gamedata

import (
	"bytes"
	"io/fs"
	"os"
	"testing"
)

// TestEmbeddedSets checks that each embedded set holds exactly the files
// of its source directory, with the same bytes, each under its bare file
// name. With the compressed_embeds tag it checks the zip archives the
// Makefile built.
func TestEmbeddedSets(t *testing.T) {
	for _, set := range []struct {
		dir  string
		open func() (fs.FS, error)
	}{
		{"metadata", Metadata},
		{"cheats", Cheats},
	} {
		t.Run(set.dir, func(t *testing.T) {
			fsys, err := set.open()
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			want, err := os.ReadDir(set.dir)
			if err != nil {
				t.Fatalf("read %s: %v", set.dir, err)
			}
			got, err := fs.ReadDir(fsys, ".")
			if err != nil {
				t.Fatalf("read embedded %s: %v", set.dir, err)
			}
			if len(got) != len(want) {
				t.Fatalf("embedded %s has %d entries, want %d", set.dir, len(got), len(want))
			}
			for i, e := range got {
				if e.IsDir() || e.Name() != want[i].Name() {
					t.Fatalf("embedded entry %d is %q (dir %v), want file %q", i, e.Name(), e.IsDir(), want[i].Name())
				}
				src, err := os.ReadFile(set.dir + "/" + e.Name())
				if err != nil {
					t.Fatalf("read source %s: %v", e.Name(), err)
				}
				data, err := fs.ReadFile(fsys, e.Name())
				if err != nil {
					t.Fatalf("read embedded %s: %v", e.Name(), err)
				}
				if !bytes.Equal(data, src) {
					t.Errorf("embedded %s differs from its source file", e.Name())
				}
			}
		})
	}
}
