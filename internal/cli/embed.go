package cli

import "embed"

// Binaries are the pinned release executables for this GOOS/GOARCH.
// scripts/fetch-clis.py writes them before go build. They are not committed.
//
//go:embed bin/himalaya bin/calendula bin/cardamum bin/ortie
var Binaries embed.FS
