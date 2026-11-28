# MCPager

One static binary that serves MCP over Streamable HTTP and wraps the Pimalaya CLIs `himalaya`, `calendula`, and `cardamum`.

Accounts are joined by name. `[accounts.work]` in each CLI's own config is the same account. The server does not speak IMAP, CalDAV, or CardDAV. Mail, calendar, and contacts tools are not in this tree yet. The process starts, checks the embedded CLI versions, and serves an empty tool list.

Auth is the `MCPAGER_TOKEN` environment variable, sent as `Authorization: Bearer`. There is no OAuth. The example config has no secrets.

## Build

Requires Go 1.25 or newer, Python 3, and network access to GitHub to download the pinned CLI archives.

```text
make build
```

That runs `scripts/fetch-clis.py`, which checks each tarball against `build/clis.lock.json`, then:

```text
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/mcpager ./cmd/mcpager
```

The three CLI binaries for this machine are embedded. They are not committed.

```text
make test
```

## Run

```text
export MCPAGER_TOKEN='replace-with-a-long-random-token'
./dist/mcpager -config config.example.toml
```

The example listens on `127.0.0.1:8080`. Clients POST to `http://127.0.0.1:8080/mcp`.

Each CLI still reads its own configuration (`~/.config/himalaya/config.toml`, `~/.config/calendula/config.toml`, `~/.config/cardamum/config.toml`, or the XDG and `~/.*rc` layers documented in `AGENTS.md`). Optional `[cli.*.config]` entries in the MCPager file are extra `-c` paths for a later tool. They are empty in the example.

## Layout

`AGENTS.md` is the rule set for changing this server: wrap the CLIs, join accounts by name, static bearer token only, embed the pinned binaries.
