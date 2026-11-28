package cli

import (
	"embed"
	"encoding/json"
	"fmt"
)

// The lock file is the same document scripts/fetch-clis.py reads.
//
//go:embed lock/clis.lock.json
var lockFS embed.FS

type lockFile struct {
	CLIs []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"clis"`
}

func lockedVersions() (map[string]string, error) {
	raw, err := lockFS.ReadFile("lock/clis.lock.json")
	if err != nil {
		return nil, err
	}
	var file lockFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(file.CLIs))
	for _, cli := range file.CLIs {
		out[cli.Name] = cli.Version
	}
	for _, name := range Names {
		if out[name] == "" {
			return nil, fmt.Errorf("lock file missing %s", name)
		}
	}
	return out, nil
}
