package cli

import "embed"

// Binaries are the pinned release executables for this GOOS/GOARCH,
// plus the static cat and writefile helpers built beside them.
// scripts/fetch-clis.py writes them before go build. They are not committed.
//
//go:embed bin/himalaya bin/calendula bin/cardamum bin/ortie bin/cat bin/writefile
var Binaries embed.FS
