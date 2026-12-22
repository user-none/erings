// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

// Command capture replays a recorded session against a disc with no display,
// running as fast as possible, and writes framebuffer screenshots plus a
// capture log with per-window frame stats for regression comparison. It is
// headless and unattended: a self-aborting
// watchdog kills the run if the emulation freezes or collapses below a
// throughput floor instead of pinning a CPU.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/user-none/eblitui/romloader"
	"github.com/user-none/erings/core"
	"github.com/user-none/erings/internal/replay"
)

// Watchdog thresholds. The run loop has no pacing, so a healthy headless run
// completes frames far above realtime; fewer than floor completions in a
// one-second window means each frame costs ~100ms of pure compute, which is
// already a broken run with wide margin. freezeGap is measured from the last
// completed frame, so a stalled RunFrame grows it monotonically (frozen)
// while a merely slow run keeps it fresh (slow).
const (
	healthFloor = 10              // minimum completed frames per window
	healthWin   = 1 * time.Second // sampling window / tick
	freezeGap   = 2 * time.Second // no completion for this long => frozen
)

// Exit codes. 0 clean, 1 usage/load (via log.Fatal), 2 watchdog abort.
const exitWatchdog = 2

func main() {
	log.SetFlags(0)

	biosPath := flag.String("bios", "", "Path to Saturn BIOS ROM (512KB). Optional - if omitted, the HLE BIOS boots the disc directly.")
	fastBoot := flag.Bool("fast-boot", false, "Skip the real BIOS boot animation and enter the disc IP directly (real BIOS only; no effect with the HLE BIOS).")
	outDir := flag.String("out", "capture_output", "Output root directory for captured artifacts (created if missing).")
	loadState := flag.String("load-state", "", "Path to a save state file to load at startup, replaying inputs from there. Requires the same disc and BIOS the state was captured with; the replay must have been recorded from this state.")
	renderer := flag.String("renderer", core.RendererNames()[0], "Renderer, in any case: one of "+strings.Join(core.RendererNames(), ", ")+". A graphics API that cannot initialize exits.")
	upscale := flag.String("upscale", "1x", "Internal resolution: 1x (native), 2x, 4x, 8x, or 16x.")
	deinterlace := flag.Bool("deinterlace", false, "Deinterlace: remove comb artifacts in interlaced games.")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: capture [flags] <disc> <replay>")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(1)
	}
	discPath := flag.Arg(0)
	replayPath := flag.Arg(1)

	emu := core.NewEmulator()
	if err := emu.SetUpscale(*upscale); err != nil {
		log.Fatalf("upscale: %v", err)
	}
	if err := emu.SetDeinterlace(*deinterlace); err != nil {
		log.Fatalf("deinterlace: %v", err)
	}
	rendererValue, ok := rendererOption(*renderer)
	if !ok {
		log.Fatalf("renderer: unknown %q (one of %s)", *renderer, strings.Join(core.RendererNames(), ", "))
	}
	emu.SetOption("renderer", rendererValue)

	if *biosPath != "" {
		biosData, err := os.ReadFile(*biosPath)
		if err != nil {
			log.Fatalf("failed to read BIOS: %v", err)
		}
		if err := emu.SetBIOS("main_bios", biosData); err != nil {
			log.Fatalf("failed to set BIOS: %v", err)
		}
	}

	disc, err := romloader.OpenDisc(discPath)
	if err != nil {
		log.Fatalf("failed to open disc: %v", err)
	}
	emu.SetDisc(disc)

	rf, err := replay.Load(replayPath)
	if err != nil {
		log.Fatalf("failed to load replay file %q: %v", replayPath, err)
	}
	if !rf.Supported() {
		log.Printf("Warning: replay file version %d is newer than this tool reads (%d)", rf.Version, replay.Version)
	}
	rawID := readGameID(disc)
	if rf.DiscID != "" && rawID != "" && rf.DiscID != rawID {
		log.Printf("Warning: replay disc %q does not match loaded disc %q", rf.DiscID, rawID)
	}
	player := replay.NewPlayer(rf)

	if *fastBoot {
		emu.SetOption("fast_boot", "true")
	}

	// The product number comes from an arbitrary disc image, so sanitize it
	// before using it in a filename or printing it: a crafted field could
	// contain path separators (traversal out of the output directory) or
	// terminal control bytes.
	id := sanitizeID(rawID)
	ts := time.Now().Unix()

	shotsDir := filepath.Join(*outDir, "screenshots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		log.Fatalf("failed to create output directory %q: %v", shotsDir, err)
	}
	logsDir := filepath.Join(*outDir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		log.Fatalf("failed to create output directory %q: %v", logsDir, err)
	}
	logPath := filepath.Join(logsDir, captureLogName(id, ts))
	logFile, err := os.Create(logPath)
	if err != nil {
		log.Fatalf("failed to create capture log %q: %v", logPath, err)
	}
	defer logFile.Close()
	// Run milestones go to both stdout and the capture log; per-window frame
	// stats go to the log only.
	echo := io.MultiWriter(os.Stdout, logFile)

	if err := emu.Start(); err != nil {
		log.Fatalf("emulator start failed: %v", err)
	}
	if got := emu.RenderInfo().Backend; got != rendererValue {
		log.Fatalf("renderer: %s did not initialize (running %s)", rendererValue, got)
	}

	// State load happens after Start so the boot path has run (HLE
	// service hooks wired, workers spawned but parked) and before the
	// first RunFrame, satisfying Deserialize's frame-boundary
	// constraint.
	if *loadState != "" {
		stateData, err := os.ReadFile(*loadState)
		if err != nil {
			log.Fatalf("failed to read save state %q: %v", *loadState, err)
		}
		if err := emu.Deserialize(stateData); err != nil {
			log.Fatalf("failed to load save state %q: %v", *loadState, err)
		}
		fmt.Fprintf(echo, "[CAPTURE] loaded state %s\n", *loadState)
	}

	fmt.Fprintf(echo, "[CAPTURE] replaying %s (%d frames, %d screenshots), disc=%s -> %s\n",
		replayPath, rf.Frames, len(rf.Screenshots), id, shotsDir)
	fmt.Fprintf(logFile, "[RENDER] renderer: %s\n", emu.RendererName())
	gpuFellBack := false

	start := time.Now()
	wd := newWatchdog(start, io.MultiWriter(os.Stderr, logFile))
	wd.run()

	// Per-window RunFrame stats, logged every region-fps frames (one emulated
	// second per window). The run is unpaced, so fps is host throughput over
	// the window's wall time, while game_fps counts VDP1 framebuffer swaps
	// against the window's emulated time - the game's internal rate,
	// independent of host speed.
	windowFrames := 0
	windowStart := start
	swapCountStart := emu.VDP1SwapCount()
	frameTimeMin := time.Duration(math.MaxInt64)
	frameTimeMax := time.Duration(0)
	frameTimeSum := time.Duration(0)

	frameNum := 0
	shots := 0

	// flushWindow logs the current window's stats and resets it. Callers
	// guarantee windowFrames > 0.
	flushWindow := func() {
		swapCountNow := emu.VDP1SwapCount()
		line := frameStatsLine(frameNum,
			float64(windowFrames)/time.Since(windowStart).Seconds(),
			float64(swapCountNow-swapCountStart)*float64(emu.GetTiming().FPS)/float64(windowFrames),
			float64(frameTimeMin.Microseconds())/1000.0,
			float64(frameTimeMax.Microseconds())/1000.0,
			float64(frameTimeSum.Microseconds())/1000.0/float64(windowFrames))
		fmt.Fprintln(logFile, line)

		windowFrames = 0
		windowStart = time.Now()
		swapCountStart = swapCountNow
		frameTimeMin = time.Duration(math.MaxInt64)
		frameTimeMax = 0
		frameTimeSum = 0
	}
	for {
		rec, active := player.Next()
		if !active {
			break
		}
		for p := 0; p < replay.Players; p++ {
			emu.SetInput(p, rec.Buttons[p])
			emu.SetAnalog(p, rec.Analog[p])
		}
		runStart := time.Now()
		emu.RunFrame()
		runDur := time.Since(runStart)
		wd.frameDone()
		if err := emu.GPUError(); err != nil && !gpuFellBack {
			gpuFellBack = true
			fmt.Fprintf(logFile, "[RENDER] frame %d: GPU renderer failed, now software: %v\n", frameNum, err)
		}

		windowFrames++
		if runDur < frameTimeMin {
			frameTimeMin = runDur
		}
		if runDur > frameTimeMax {
			frameTimeMax = runDur
		}
		frameTimeSum += runDur

		if player.ShouldScreenshot() {
			name := screenshotName(id, ts, frameNum)
			if err := writeScreenshot(filepath.Join(shotsDir, name), emu); err != nil {
				log.Fatalf("failed to write screenshot %q: %v", name, err)
			}
			shots++
		}
		frameNum++

		if windowFrames >= emu.GetTiming().FPS {
			flushWindow()
		}
	}

	// A replay rarely ends exactly on a window boundary; flush the partial
	// window so short runs still produce stats.
	if windowFrames > 0 {
		flushWindow()
	}

	fmt.Fprintf(echo, "[CAPTURE] done: %d frames, %d screenshots -> %s (%.1fs)\n",
		frameNum, shots, shotsDir, time.Since(start).Seconds())
}

// captureLogName builds the capture log filename id_ts.log, matching the
// id/timestamp scheme used by screenshotName.
func captureLogName(id string, ts int64) string {
	return fmt.Sprintf("%s_%d.log", id, ts)
}

// frameStatsLine formats one per-window frame stats line in the same format
// dev_runner prints: window frame rate, VDP1 swap rate, and min/max/avg
// RunFrame compute time in milliseconds.
func frameStatsLine(frame int, fps, gameFPS, fmin, fmax, favg float64) string {
	return fmt.Sprintf("frame %d  fps %.2f  game_fps %.2f | fmin %.3f, fmax %.3f, favg %.3f ms",
		frame, fps, gameFPS, fmin, fmax, favg)
}

// readGameID reads the 10-byte product number from the disc's IP header
// (offset $20 in the IP user data) and returns it with trailing spaces
// trimmed. Returns "" if the disc is nil, unreadable, or doesn't have a
// Saturn IP header.
func readGameID(disc *romloader.Disc) string {
	if disc == nil {
		return ""
	}
	data, err := disc.ReadSector(0)
	if err != nil || len(data) < 16+0x2A {
		return ""
	}
	user := data[16:]
	if string(user[0:16]) != "SEGA SEGASATURN " {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(user[0x20:0x2A]), " "))
}

// rendererOption is the renderer option value a -renderer flag names,
// matched in any case, and whether it names one.
func rendererOption(name string) (string, bool) {
	for _, v := range core.RendererNames() {
		if strings.EqualFold(name, v) {
			return v, true
		}
	}
	return "", false
}

// sanitizeID reduces a disc product number to a safe filename component,
// replacing anything outside [A-Za-z0-9._-] with '_'. An empty or
// fully-stripped id becomes "unknown".
func sanitizeID(id string) string {
	if id == "" {
		return "unknown"
	}
	out := make([]byte, len(id))
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '.', c == '_', c == '-':
			out[i] = c
		default:
			out[i] = '_'
		}
	}
	return string(out)
}

// screenshotName builds the artifact filename id_ts_framenum.png.
func screenshotName(id string, ts int64, frame int) string {
	return fmt.Sprintf("%s_%d_%d.png", id, ts, frame)
}

// writeScreenshot encodes the emulator's current framebuffer to a PNG file.
func writeScreenshot(path string, emu *core.Emulator) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return encodeFramebufferPNG(f, emu.GetFramebuffer(), emu.GetFramebufferStride(), emu.GetActiveHeight())
}

// encodeFramebufferPNG writes the raw RGBA framebuffer as a lossless PNG.
// The framebuffer byte order matches image.RGBA. Rows are copied honoring the
// source stride, and copying stops if fb is shorter than stride*height.
func encodeFramebufferPNG(w io.Writer, fb []byte, stride, height int) error {
	width := stride / 4
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid framebuffer dimensions %dx%d (stride %d)", width, height, stride)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	rowBytes := width * 4
	for y := 0; y < height; y++ {
		src := y * stride
		if src+rowBytes > len(fb) {
			break
		}
		dst := y * img.Stride
		copy(img.Pix[dst:dst+rowBytes], fb[src:src+rowBytes])
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	return enc.Encode(w, img)
}

// healthState is the watchdog's classification of recent throughput.
type healthState int

const (
	healthy healthState = iota
	slow
	frozen
)

// classifyHealth decides run health from the gap since the last completed
// frame and the number of frames completed in the last window. A stale gap
// means nothing is coming out (frozen) regardless of the draining rate; an
// in-range gap with too few completions is merely slow.
func classifyHealth(gap time.Duration, framesInWindow uint64) healthState {
	if gap > freezeGap {
		return frozen
	}
	if framesInWindow < healthFloor {
		return slow
	}
	return healthy
}

// watchdog aborts the process if emulation throughput collapses. The run loop
// updates the atomics after each completed frame; a separate goroutine samples
// them once per window.
type watchdog struct {
	start             time.Time
	out               io.Writer
	completed         atomic.Uint64
	lastCompleteNanos atomic.Int64
}

func newWatchdog(start time.Time, out io.Writer) *watchdog {
	wd := &watchdog{start: start, out: out}
	// Seed so the gap isn't stale before the first frame completes.
	wd.lastCompleteNanos.Store(start.UnixNano())
	return wd
}

// frameDone records a completed frame. Called once per RunFrame.
func (wd *watchdog) frameDone() {
	wd.completed.Add(1)
	wd.lastCompleteNanos.Store(time.Now().UnixNano())
}

// run starts the sampling goroutine.
func (wd *watchdog) run() {
	go func() {
		ticker := time.NewTicker(healthWin)
		defer ticker.Stop()
		var prev uint64
		for range ticker.C {
			now := time.Now()
			cur := wd.completed.Load()
			d := cur - prev
			prev = cur
			gap := time.Duration(now.UnixNano() - wd.lastCompleteNanos.Load())

			switch classifyHealth(gap, d) {
			case frozen:
				fmt.Fprintf(wd.out,
					"\n[WATCHDOG] emulation frozen: no frame completed for %v (%d frames total); aborting\n",
					gap.Round(time.Millisecond), cur)
				buf := make([]byte, 1<<20)
				n := runtime.Stack(buf, true)
				wd.out.Write(buf[:n])
				fmt.Fprintln(wd.out, "[WATCHDOG] end of stack dump")
				os.Exit(exitWatchdog)
			case slow:
				elapsed := now.Sub(wd.start)
				fps := float64(cur) / elapsed.Seconds()
				fmt.Fprintf(wd.out,
					"\n[WATCHDOG] emulation too slow: %d frames in the last %v (%.1f fps avg over %v); aborting\n",
					d, healthWin, fps, elapsed.Round(time.Millisecond))
				os.Exit(exitWatchdog)
			}
		}
	}()
}
