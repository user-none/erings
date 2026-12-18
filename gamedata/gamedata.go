// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package gamedata holds per-title data embedded into erings.
package gamedata

import "embed"

// Metadata holds one JSON file per title under metadata/, named by the
// game key, a slug made from the title, for example
// metadata/virtua-fighter.json. The product numbers read from the disc's
// IP header are in the title's releases.
//
//go:embed metadata/*.json
var Metadata embed.FS

// Cheats holds one JSON file per title under cheats/, named by the same
// game key as the title's metadata file. Each file has the master codes
// and the cheats in sets, each set with the game IDs and CRC-32s of the
// builds it applies to (see content.GameCheats).
//
//go:embed cheats/*.json
var Cheats embed.FS

// Rumbles holds the .erumble rumble files under rumbles/, one per game,
// named by the same game key as the game's metadata file, for example
// rumbles/bulk-slash.erumble. A file's variant statements name the builds
// of the game it applies to.
//
//go:embed rumbles/*.erumble
var Rumbles embed.FS
