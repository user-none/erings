// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !compressed_embeds

package gamedata

import (
	"embed"
	"io/fs"
)

//go:embed metadata/*.json
var metadataFiles embed.FS

//go:embed cheats/*.json
var cheatFiles embed.FS

// Metadata returns the metadata files, one JSON file per title named by
// the game key, a slug made from the title, for example
// virtua-fighter.json. The product numbers read from the disc's IP header
// are in the title's releases.
func Metadata() (fs.FS, error) {
	return fs.Sub(metadataFiles, "metadata")
}

// Cheats returns the cheat files, one JSON file per title named by the
// same game key as the title's metadata file. Each file has the master
// codes and the cheats in sets, each set with the game IDs and CRC-32s of
// the builds it applies to.
func Cheats() (fs.FS, error) {
	return fs.Sub(cheatFiles, "cheats")
}
