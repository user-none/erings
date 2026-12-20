// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package gamedata holds per-title data embedded into erings.
//
// Metadata and Cheats return the metadata and cheat files. A build with
// the compressed_embeds tag embeds each set as a zip archive of its
// directory, built by the Makefile; other builds embed the files as
// stored.
package gamedata

import "embed"

// Rumbles holds the .erumble rumble files under rumbles/, one per game,
// named by the same game key as the game's metadata file, for example
// rumbles/bulk-slash.erumble. A file's variant statements name the builds
// of the game it applies to.
//
//go:embed rumbles/*.erumble
var Rumbles embed.FS
