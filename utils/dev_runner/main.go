// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/pprof"
	"strings"
	"syscall"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/user-none/eblitui/romloader"
	"github.com/user-none/eblitui/rumble"
	"github.com/user-none/erings/core"
	"github.com/user-none/erings/internal/debugserver"
	"github.com/user-none/erings/internal/replay"
)

// memProfileRate is the bytes allocated per sampled allocation while
// -memprofile is set.
const memProfileRate = 4096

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

// writeMemProfile writes the allocation profile to path, every
// allocation sampled since start, when path is set.
func writeMemProfile(path string) {
	if path == "" {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		log.Printf("Warning: failed to create memory profile %q: %v", path, err)
		return
	}
	defer f.Close()
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		log.Printf("Warning: failed to write memory profile %q: %v", path, err)
	}
}

func main() {
	biosPath := flag.String("bios", "", "Path to Saturn BIOS ROM (512KB). Optional - if omitted, the HLE BIOS boots the disc directly.")
	discPath := flag.String("disc", "", "Path to CHD V5, cue, or zip (cue/bin) disc image.")
	cpuProfile := flag.String("cpuprofile", "", "Write CPU profile to file.")
	memProfile := flag.String("memprofile", "", "Write an allocation profile to file on exit (go tool pprof -sample_index=alloc_space).")
	dumpDir := flag.String("dump-dir", ".", "Directory to write memory dumps into (created if missing).")
	savePath := flag.String("save", "", "Path to backup-RAM save file. If a directory, uses <gameid>.srm inside it. Loaded on start (if it exists) and written on close.")
	fastBoot := flag.Bool("fast-boot", false, "Skip the real BIOS boot animation and enter the disc IP directly (real BIOS only).")
	record := flag.String("record", "", "Record a replay file (JSON) of per-frame input and screenshot markers.")
	replayPath := flag.String("replay", "", "Replay a recorded input file (JSON). Recorded input is mixed with live input so you can still press buttons.")
	loadState := flag.String("load-state", "", "Path to a save state file to load at startup. Requires the same disc and BIOS the state was captured with.")
	rumblePath := flag.String("rumble", "", "Path to a rumble file that drives gamepad vibration from game memory (see eblitui/rumble FORMAT.md).")
	rumbleVariant := flag.String("rumble-variant", "", "Variant of the -rumble file to bind. Required when the file declares two or more variants.")
	enableDebugServer := flag.Bool("debug-server", false, "Enable the debug server, bound to 127.0.0.1.")
	debugServerPort := flag.Int("debug-server-port", 5000, "Debug server TCP port.")
	p1Pad := flag.String("p1-pad", "0", "Gamepad index for player 1, or \"none\". Keyboard is always player 1.")
	p2Pad := flag.String("p2-pad", "1", "Gamepad index for player 2, or \"none\".")
	analog := flag.Bool("analog", false, "Send the left stick and the L/R triggers as analog input. A game that lists E in its IP header sees a 3D pad in analog mode.")
	renderer := flag.String("renderer", core.RendererNames()[0], "Renderer, in any case: one of "+strings.Join(core.RendererNames(), ", ")+". A graphics API that cannot initialize exits.")
	upscale := flag.String("upscale", "1x", "Internal resolution: 1x (native), 2x, 4x, 8x, or 16x.")
	deinterlace := flag.Bool("deinterlace", false, "Deinterlace: remove comb artifacts in interlaced games.")
	meshTransparency := flag.Bool("mesh-transparency", false, "Mesh transparency: show checkerboard shadows and effects, on sprites and backgrounds, as 50% transparency.")
	expandedColor := flag.Bool("expanded-color", false, "Expanded color: use the full color range and smooth shading and blending.")
	flag.Parse()

	if *record != "" && *replayPath != "" {
		log.Fatal("-record and -replay are mutually exclusive")
	}

	p1PadSet, p2PadSet := false, false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "p1-pad":
			p1PadSet = true
		case "p2-pad":
			p2PadSet = true
		}
	})
	padAssign, padErr := resolvePadAssignment(*p1Pad, *p2Pad, p1PadSet, p2PadSet)
	if padErr != nil {
		log.Fatal(padErr)
	}

	var cpuProfileFile *os.File
	if *cpuProfile != "" {
		f, err := os.Create(*cpuProfile)
		if err != nil {
			log.Fatalf("failed to create CPU profile: %v", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatalf("failed to start CPU profile: %v", err)
		}
		cpuProfileFile = f
	}
	if *memProfile != "" {
		// Sample an allocation per 4 KB allocated rather than the
		// default 512 KB, so the small allocations a frame makes
		// show up in a run of a few minutes.
		runtime.MemProfileRate = memProfileRate
	}

	if *biosPath == "" && *discPath == "" {
		fmt.Fprintln(os.Stderr, "Usage: saturn -bios <path> [-disc <path>]  OR  saturn -disc <path>  (HLE BIOS)")
		os.Exit(1)
	}

	emu := core.NewEmulator()
	printStartStage("Applying settings")
	if err := emu.SetUpscale(*upscale); err != nil {
		log.Fatalf("upscale: %v", err)
	}
	if err := emu.SetDeinterlace(*deinterlace); err != nil {
		log.Fatalf("deinterlace: %v", err)
	}
	if err := emu.SetMeshTransparency(*meshTransparency); err != nil {
		log.Fatalf("mesh transparency: %v", err)
	}
	if err := emu.SetExpandedColor(*expandedColor); err != nil {
		log.Fatalf("expanded color: %v", err)
	}
	rendererValue, ok := rendererOption(*renderer)
	if !ok {
		log.Fatalf("renderer: unknown %q (one of %s)", *renderer, strings.Join(core.RendererNames(), ", "))
	}
	emu.SetOption("renderer", rendererValue)

	if *biosPath != "" {
		printStartStage("Loading BIOS")
		biosData, err := os.ReadFile(*biosPath)
		if err != nil {
			log.Fatalf("failed to read BIOS: %v", err)
		}
		if err := emu.SetBIOS("main_bios", biosData); err != nil {
			log.Fatalf("failed to set BIOS: %v", err)
		}
	}

	var disc *romloader.Disc
	var err error
	if *discPath != "" {
		printStartStage("Opening disc")
		disc, err = romloader.OpenDisc(*discPath)
		if err != nil {
			log.Fatalf("failed to open disc: %v", err)
		}
		printDiscInfo(disc)
		emu.SetDisc(disc)
	}

	var rumbleEngine *rumble.Engine
	if *rumblePath != "" {
		printStartStage("Loading rumble")
		rumbleEngine, err = loadRumbleEngine(*rumblePath, *rumbleVariant, emu)
		if err != nil {
			log.Fatalf("failed to load rumble file: %v", err)
		}
		fmt.Printf("[RUMBLE] loaded %s\n", *rumblePath)
	}

	resolvedSavePath := resolveSavePath(*savePath, disc)
	if resolvedSavePath != "" {
		printStartStage("Loading save data")
		loadSaveFile(emu, resolvedSavePath)
	}

	var recorder *replay.Recorder
	if *record != "" {
		recorder = replay.NewRecorder()
		fmt.Printf("[REPLAY] recording to %s\n", *record)
	}

	var player *replay.Player
	if *replayPath != "" {
		printStartStage("Loading replay")
		rf, err := replay.Load(*replayPath)
		if err != nil {
			log.Fatalf("failed to load replay file %q: %v", *replayPath, err)
		}
		if !rf.Supported() {
			log.Printf("Warning: replay file version %d is newer than this tool reads (%d)", rf.Version, replay.Version)
		}
		if id := readGameID(disc); rf.DiscID != "" && id != "" && rf.DiscID != id {
			log.Printf("Warning: replay disc %q does not match loaded disc %q", rf.DiscID, id)
		}
		player = replay.NewPlayer(rf)
		fmt.Printf("[REPLAY] replaying %s (%d frames, %d screenshots)\n", *replayPath, rf.Frames, len(rf.Screenshots))
	}

	// SIGINT/SIGTERM handler. Flushes the save file (if -save was
	// given), the replay file (if -record was given), and stops the CPU
	// profile (if -cpuprofile was given) before exiting. Without this,
	// CTRL-C would skip all three - the normal close-path only runs when
	// ebiten exits cleanly.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		if resolvedSavePath != "" {
			writeSaveFile(emu, resolvedSavePath)
		}
		if recorder != nil {
			if err := recorder.Write(*record, readGameID(disc)); err != nil {
				log.Printf("Warning: failed to write replay file %q: %v", *record, err)
			}
		}
		if cpuProfileFile != nil {
			pprof.StopCPUProfile()
			cpuProfileFile.Close()
		}
		writeMemProfile(*memProfile)
		os.Exit(0)
	}()

	if *fastBoot {
		emu.SetOption("fast_boot", "true")
	}

	printStartStage("Starting")
	stopStartProgress := watchStartProgress(emu)
	err = emu.Start()
	stopStartProgress()
	if err != nil {
		log.Fatalf("emulator start failed: %v", err)
	}
	if got := emu.RenderInfo().Backend; got != rendererValue {
		log.Fatalf("renderer: %s did not initialize (running %s)", rendererValue, got)
	}
	fmt.Printf("[RENDER] renderer: %s\n", emu.RendererName())

	// State load happens after Start so the boot path has run (HLE
	// service hooks wired, workers spawned but parked) and before the
	// first RunFrame, satisfying Deserialize's frame-boundary
	// constraint.
	if *loadState != "" {
		printStartStage("Loading save state")
		stateData, err := os.ReadFile(*loadState)
		if err != nil {
			log.Fatalf("failed to read save state %q: %v", *loadState, err)
		}
		if err := emu.Deserialize(stateData); err != nil {
			log.Fatalf("failed to load save state %q: %v", *loadState, err)
		}
		fmt.Printf("[STATE] loaded %s\n", *loadState)
	}

	ebiten.SetWindowTitle("Saturn")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(60)

	ebiten.SetWindowSize(800, 600)
	ebiten.SetWindowSizeLimits(400, 300, -1, -1)

	// Frame rate comes from the core's region (60 NTSC / 50 PAL), read once
	// after Start so the audio sizing and pacing match the loaded game.
	fps := emu.GetTiming().FPS

	printStartStage("Opening audio device")
	audioPlayer, err := newAudioPlayer(fps)
	if err != nil {
		log.Printf("Warning: audio initialization failed: %v", err)
	}

	g := &game{
		emu:         emu,
		audioPlayer: audioPlayer,
		fps:         fps,
		sharedInput: &sharedInput{},
		sharedFB:    newSharedFramebuffer(maxFBWidth, maxFBHeight),
		control:     newEmuControl(),
		emuDone:     make(chan struct{}),
		keyMap:      buildKeyMap(),
		padMap:      buildPadMap(),
		padAssign:   padAssign,
		analog:      *analog,
		dumpDir:     *dumpDir,
		recorder:    recorder,
		player:      player,

		rumbleEngine: rumbleEngine,
		sharedMotors: &sharedMotors{},
	}

	if *enableDebugServer {
		if *debugServerPort < 1 || *debugServerPort > 65535 {
			log.Fatalf("debug server port must be 1-65535")
		}
		s, err := debugserver.Start(*debugServerPort, emu, &g.paused)
		if err != nil {
			log.Fatalf("failed to start debug server: %v", err)
		}
		g.debugServer = s
		fmt.Printf("[DEBUGSERVER] listening on 127.0.0.1:%d\n", *debugServerPort)
	}

	g.startWatchdog()
	go g.emulationLoop()

	runErr := ebiten.RunGame(g)

	// Always run the close path on any clean exit (Cmd+Q, window-X,
	// ebiten.Termination). On macOS Cmd+Q goes through AppKit and
	// does NOT raise a Unix signal, so the SIGINT goroutine never
	// fires for those paths - the save flush + pprof flush + disc
	// release have to happen here.
	g.close()
	if resolvedSavePath != "" {
		writeSaveFile(emu, resolvedSavePath)
	}
	if recorder != nil {
		if err := recorder.Write(*record, readGameID(disc)); err != nil {
			log.Printf("Warning: failed to write replay file %q: %v", *record, err)
		}
	}
	if cpuProfileFile != nil {
		pprof.StopCPUProfile()
		cpuProfileFile.Close()
	}
	writeMemProfile(*memProfile)
	if disc != nil {
		disc.Close()
	}

	// ebiten.Termination is the sentinel ebiten returns for a normal
	// window close - not a fatal error. Only escalate other errors.
	if runErr != nil && !errors.Is(runErr, ebiten.Termination) {
		log.Fatal(runErr)
	}
}
