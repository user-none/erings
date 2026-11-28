// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || windows

package vulkan

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/user-none/erings/internal/hostgpu"
	"github.com/user-none/erings/internal/hostgpu/compile"
	"github.com/user-none/erings/internal/hostgpu/compile/spirv"
	"github.com/user-none/erings/internal/hostgpu/devicetest"
)

// openDevice opens the device for a test, skipping when no usable
// Vulkan device is available, and closes it when the test ends.
func openDevice(tb testing.TB) *device {
	tb.Helper()
	dev, err := Open()
	if err != nil {
		if errors.Is(err, hostgpu.ErrUnavailable) {
			tb.Skip(err)
		}
		tb.Fatal(err)
	}
	tb.Cleanup(dev.Close)
	tb.Logf("device %s", dev.Name())
	return dev.(*device)
}

// TestSharedInstanceOutlivesClose opens two devices after Warm, closes
// the first, and runs devicetest.RoundTrip on the second: a device's
// Close leaves the shared instance the other device runs on.
func TestSharedInstanceOutlivesClose(t *testing.T) {
	if err := Warm(); err != nil {
		if errors.Is(err, hostgpu.ErrUnavailable) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	first := openDevice(t)
	second := openDevice(t)
	if first.instance != second.instance {
		t.Fatalf("devices on instances %#x and %#x, want one shared", first.instance, second.instance)
	}
	first.Close()
	devicetest.RoundTrip(t, second)
}

// TestRoundTrip runs devicetest.RoundTrip on the device.
func TestRoundTrip(t *testing.T) {
	devicetest.RoundTrip(t, openDevice(t))
}

// TestSubmissionsReleased runs devicetest.SubmissionsReleased on the
// device.
func TestSubmissionsReleased(t *testing.T) {
	devicetest.SubmissionsReleased(t, openDevice(t))
}

// TestCloseWhileEncoding runs devicetest.CloseWhileEncoding on the
// device, which openDevice's cleanup closes.
func TestCloseWhileEncoding(t *testing.T) {
	devicetest.CloseWhileEncoding(t, openDevice(t))
}

// TestEncodeAfterCommit runs devicetest.EncodeAfterCommit on the
// device.
func TestEncodeAfterCommit(t *testing.T) {
	devicetest.EncodeAfterCommit(t, openDevice(t))
}

// TestHostErrorReported runs devicetest.HostErrorReported on the
// device.
func TestHostErrorReported(t *testing.T) {
	devicetest.HostErrorReported(t, openDevice(t))
}

// TestCommandsNoAllocs runs devicetest.CommandsNoAllocs on the
// device.
func TestCommandsNoAllocs(t *testing.T) {
	devicetest.CommandsNoAllocs(t, openDevice(t))
}

// failingSources are a parent with one word buffer type and a
// subpackage whose entries Big0 to Big2 build and whose entry Over
// binds 33 buffers, one more than maxBindings. Over has the smallest
// SPIR-V, so Build takes it last.
func failingSources() (parent, sub compile.Source) {
	const path = "example.com/compute"
	var b strings.Builder
	b.WriteString("package sub\n\nimport \"example.com/compute\"\n")
	for k := range 3 {
		fmt.Fprintf(&b, "\nfunc Big%d(w *compute.Words, i uint32) {\n", k)
		for j := range 64 {
			fmt.Fprintf(&b, "\tw[(i+%d)&255] = w[(i+%d)&255] + %d\n", j, j+1, j*(k+1))
		}
		b.WriteString("}\n")
	}
	names := make([]string, maxBindings+1)
	for j := range names {
		names[j] = fmt.Sprintf("w%d", j)
	}
	fmt.Fprintf(&b, "\nfunc Over(%s *compute.Words, i uint32) {\n", strings.Join(names, ", "))
	for j := range names {
		fmt.Fprintf(&b, "\tw%d[i&255] = i\n", j)
	}
	b.WriteString("}\n")
	return compile.Source{Path: path, Files: fstest.MapFS{"buffers.go": {Data: []byte("package compute\n\ntype Words [256]uint32\n")}}},
		compile.Source{Path: path + "/sub", Files: fstest.MapFS{"sub.go": {Data: []byte(b.String())}}, Entries: []string{"Big0", "Over", "Big1", "Big2"}}
}

// entryCounter is a BuildObserver that counts the entries started and
// finished and records a worker number out of range.
type entryCounter struct {
	mu       sync.Mutex
	workers  int
	started  int
	finished int
	faults   []string
}

func (c *entryCounter) Stage(hostgpu.BuildStage) {}

func (c *entryCounter) Entries(total, workers int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.workers = workers
}

func (c *entryCounter) EntryStarted(worker int, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if worker < 0 || worker >= c.workers {
		c.faults = append(c.faults, fmt.Sprintf("%s started on worker %d of %d", name, worker, c.workers))
	}
	c.started++
}

func (c *entryCounter) EntryFinished(worker int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if worker < 0 || worker >= c.workers {
		c.faults = append(c.faults, fmt.Sprintf("entry finished on worker %d of %d", worker, c.workers))
	}
	c.finished++
}

// TestBuildFailureKeepsPipelines builds a module whose smallest entry
// fails its binding limit check: the build returns that entry's error,
// every other entry was started before it and built, every started
// entry finished, and the device keeps each pipeline the build created
// for Close.
func TestBuildFailureKeepsPipelines(t *testing.T) {
	parent, sub := failingSources()
	prog, err := compile.Load(parent, sub)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := compile.Lower(prog)
	if err != nil {
		t.Fatal(err)
	}
	out, err := spirv.Emit(mod)
	if err != nil {
		t.Fatal(err)
	}
	over := slices.Index(sub.Entries, "Over")
	for i, en := range out.Entries {
		if i != over && len(en.Code) <= len(out.Entries[over].Code) {
			t.Fatalf("entry %s is %d words, not larger than Over's %d: Over would not be built last", sub.Entries[i], len(en.Code), len(out.Entries[over].Code))
		}
	}
	d := openDevice(t)
	c := &entryCounter{}
	pipes, err := d.Build(mod, c)
	if pipes != nil {
		t.Errorf("failed build returned %d pipelines", len(pipes))
	}
	want := fmt.Sprintf("Over binds %d buffers", maxBindings+1)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error %v, want one containing %q", err, want)
	}
	for _, f := range c.faults {
		t.Error(f)
	}
	if c.started != len(sub.Entries) || c.finished != c.started {
		t.Errorf("%d entries started and %d finished, want %d of each", c.started, c.finished, len(sub.Entries))
	}
	if len(d.pipes) != c.started-1 {
		t.Errorf("device keeps %d pipelines, want %d: every started entry but Over", len(d.pipes), c.started-1)
	}
}

// TestBuildReports runs devicetest.BuildReports on the device and
// checks the only stage reported is the prepare stage: Vulkan has no
// whole-library compile.
func TestBuildReports(t *testing.T) {
	stages := devicetest.BuildReports(t, openDevice(t))
	if len(stages) != 1 || stages[0] != hostgpu.StagePrepare {
		t.Errorf("stages %v, want [StagePrepare]", stages)
	}
}
