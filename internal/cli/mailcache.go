package cli

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

const (
	folderCacheTTL = 10 * time.Minute
	mailCacheTTL   = 60 * time.Second
)

const (
	kindNone = iota
	kindFolder
	kindList
	kindRead
)

type mailCache struct {
	mu      sync.Mutex
	entries map[string]cached
	// gen advances whenever an account's cached mail is dropped.
	// A fetch stores only if the generation is still the one it saw start.
	gen map[string]uint64
}

type cached struct {
	expires time.Time
	val     map[string]any
}

type effect struct {
	folders  bool
	lists    bool
	readIDs  []string
	allReads bool
}

func (r *Runner) lookupMail(account string, line []string) (map[string]any, bool) {
	kind, _, key := classify(account, line)
	if kind == kindNone {
		return nil, false
	}
	r.mail.mu.Lock()
	defer r.mail.mu.Unlock()
	r.mail.init()
	entry, ok := r.mail.entries[key]
	if !ok || time.Now().After(entry.expires) {
		delete(r.mail.entries, key)
		return nil, false
	}
	return cloneMap(entry.val), true
}

func (r *Runner) mailGen(account string) uint64 {
	r.mail.mu.Lock()
	defer r.mail.mu.Unlock()
	r.mail.init()
	return r.mail.gen[account]
}

// dropIfWrite drops cached mail for a write whose reply was killed or
// canceled. The server may already have committed it.
func (r *Runner) dropIfWrite(account string, line []string) {
	_, eff, _ := classify(account, line)
	if !eff.changes() {
		return
	}
	r.mail.mu.Lock()
	defer r.mail.mu.Unlock()
	r.mail.init()
	r.mail.apply(account, eff)
}

func (r *Runner) rememberMail(account string, line []string, obj map[string]any, seen uint64) {
	kind, eff, key := classify(account, line)
	r.mail.mu.Lock()
	defer r.mail.mu.Unlock()
	r.mail.init()
	r.mail.apply(account, eff)
	if kind == kindNone || itemErrors(obj) || r.mail.gen[account] != seen {
		return
	}
	ttl := mailCacheTTL
	if kind == kindFolder {
		ttl = folderCacheTTL
	}
	r.mail.entries[key] = cached{expires: time.Now().Add(ttl), val: cloneMap(obj)}
}

func (m *mailCache) init() {
	if m.entries == nil {
		m.entries = map[string]cached{}
	}
	if m.gen == nil {
		m.gen = map[string]uint64{}
	}
}

func (e effect) changes() bool {
	return e.folders || e.lists || e.allReads || len(e.readIDs) > 0
}

func (m *mailCache) apply(account string, eff effect) {
	if !eff.changes() {
		return
	}
	m.gen[account]++
	if eff.folders {
		delete(m.entries, folderKey(account))
	}
	if eff.lists {
		prefix := "list\x00" + account + "\x00"
		for key := range m.entries {
			if strings.HasPrefix(key, prefix) {
				delete(m.entries, key)
			}
		}
	}
	if eff.allReads {
		prefix := "read\x00" + account + "\x00"
		for key := range m.entries {
			if strings.HasPrefix(key, prefix) {
				delete(m.entries, key)
			}
		}
		return
	}
	for _, id := range eff.readIDs {
		prefix := "read\x00" + account + "\x00"
		suffix := "\x00" + id
		for key := range m.entries {
			if strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix) {
				delete(m.entries, key)
			}
		}
	}
}

func classify(account string, line []string) (int, effect, string) {
	cmd, sub := verb(line)
	switch cmd {
	case "mailbox":
		if sub == "list" {
			return kindFolder, effect{}, folderKey(account)
		}
		eff := effect{folders: true}
		switch sub {
		case "create", "add":
		default:
			eff.lists = true
			eff.allReads = true
		}
		return kindNone, eff, ""
	case "envelope":
		if sub == "list" || sub == "search" {
			return kindList, effect{}, listKey(account, line)
		}
	case "message":
		ids := positionals(line)
		switch sub {
		case "read":
			if hasFlag(line, "seen") {
				return kindNone, readTouch(ids), ""
			}
			if hasFlag(line, "raw") || len(ids) != 1 {
				return kindNone, effect{}, ""
			}
			return kindRead, effect{}, readKey(account, opt(line, "mailbox"), ids[0])
		case "delete", "move":
			return kindNone, listTouch(ids), ""
		case "save":
			return kindNone, effect{lists: true}, ""
		case "compose", "reply", "forward":
			if !hasFlag(line, "send") {
				return kindNone, effect{}, ""
			}
			eff := effect{lists: true}
			if sub == "reply" || sub == "forward" {
				if len(ids) == 0 {
					eff.allReads = true
				} else {
					eff.readIDs = ids
				}
			}
			return kindNone, eff, ""
		}
	case "flag":
		return kindNone, listTouch(positionals(line)), ""
	}
	return kindNone, effect{}, ""
}

func readTouch(ids []string) effect {
	eff := effect{lists: true}
	if len(ids) == 0 {
		eff.allReads = true
		return eff
	}
	eff.readIDs = ids
	return eff
}

func listTouch(ids []string) effect {
	eff := effect{lists: true}
	if len(ids) == 0 {
		eff.allReads = true
		return eff
	}
	eff.readIDs = ids
	return eff
}

func verb(line []string) (string, string) {
	if len(line) == 0 {
		return "", ""
	}
	if len(line) > 1 && !strings.HasPrefix(line[1], "-") {
		return line[0], line[1]
	}
	return line[0], ""
}

func hasFlag(args []string, name string) bool {
	flag := "--" + name
	for _, arg := range args {
		if arg == flag || strings.HasPrefix(arg, flag+"=") {
			return true
		}
	}
	return false
}

func opt(args []string, name string) string {
	flag := "--" + name
	eq := flag + "="
	for i, arg := range args {
		if strings.HasPrefix(arg, eq) {
			return strings.TrimPrefix(arg, eq)
		}
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func positionals(args []string) []string {
	for i, arg := range args {
		if arg == "--" && i+1 < len(args) {
			return args[i+1:]
		}
	}
	return nil
}

func folderKey(account string) string {
	return "folder\x00" + account
}

func listKey(account string, line []string) string {
	return "list\x00" + account + "\x00" + strings.Join(line, "\x00")
}

func readKey(account, folder, id string) string {
	return "read\x00" + account + "\x00" + folder + "\x00" + id
}

func itemErrors(obj map[string]any) bool {
	errs, ok := obj["errors"].([]any)
	return ok && len(errs) > 0
}

func cloneMap(obj map[string]any) map[string]any {
	if obj == nil {
		return nil
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return obj
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return obj
	}
	return out
}
