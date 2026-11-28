# MCPager

One static binary that serves MCP over stateless Streamable HTTP and wraps the Pimalaya CLIs `himalaya`, `calendula`, and `cardamum`.

Accounts are joined by name. `[accounts.work]` in each CLI's own config is the same account. The server does not speak IMAP, CalDAV, or CardDAV. It runs the pinned CLIs.

Auth is the `MCPAGER_TOKEN` environment variable, sent as `Authorization: Bearer`. There is no OAuth. The example config has no secrets. Do not commit a CLI config, a password, or a token.

## Tools

Each tool runs that CLI with `--json` and, when the call names an account, `-a`. Config paths set below are repeated `-c` flags.

| Tool | Command |
| --- | --- |
| `list_accounts` | `account list` on all three, joined by name |
| `list_mailboxes` | `himalaya mailbox list` |
| `list_messages` | `himalaya envelope list` |
| `read_message` | `himalaya message read` |
| `send_message` | `himalaya message compose --send` |
| `list_calendars` | `calendula calendar list` |
| `list_events` | `calendula event list` |
| `create_event` | `calendula event add` |
| `list_addressbooks` | `cardamum addressbook list` |
| `list_contacts` | `cardamum card list` |
| `update_contact` | `cardamum card update` |

`list_accounts` keeps a name that appears in only one file. The other domains are null.

## Build

Requires Go 1.25 or newer, Python 3, and network access to GitHub to download the pinned CLI archives.

```text
make build
```

That runs `scripts/fetch-clis.py`, which checks each tarball against `build/clis.lock.json`, then:

```text
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/mcpager ./cmd/mcpager
```

The three CLI binaries for this machine are embedded. They are not committed. `make build` with `GOOS=linux GOARCH=amd64` embeds the linux amd64 builds.

```text
make test
```

## Run locally

```text
export MCPAGER_TOKEN='replace-with-a-long-random-token'
./dist/mcpager -config config.example.toml
```

The example listens on `127.0.0.1:8080`. Clients POST to `http://127.0.0.1:8080/mcp` with:

```text
Authorization: Bearer <MCPAGER_TOKEN>
Accept: application/json, text/event-stream
Content-Type: application/json
```

`GET /health` returns `ok` and does not require a token. That is the health check.

Each CLI still reads its own configuration when no path is set (`~/.config/himalaya/config.toml`, `~/.config/calendula/config.toml`, `~/.config/cardamum/config.toml`, or the XDG and `~/.*rc` layers in `AGENTS.md`). Point MCPager at those files with either the config file or the environment variables below.

## Your own data

The process starts only when `MCPAGER_TOKEN` is set. It never reads a token from a file. Passwords and tokens for mail, calendars, and contacts belong in the three CLI configs, which you supply at runtime and do not commit.

Use the same `[accounts.<name>]` in each file that should be one account. Copy the shape from the release sample, then fill in your servers:

- himalaya: [v3.0.0 sample](https://github.com/pimalaya/himalaya/blob/v3.0.0/config.sample.toml)
- calendula: [v1.0.0 sample](https://github.com/pimalaya/calendula/blob/v1.0.0/config.sample.toml)
- cardamum: [v1.0.0 sample](https://github.com/pimalaya/cardamum/blob/v1.0.0/config.sample.toml)

Prefer `password.command = "printenv HIMALAYA_IMAP_PASSWORD"` (and the same for the other CLIs) so the secret is a separate variable the CLI prints. A `password.raw` value also works if it lives only in the runtime config.

Minimal shape, with no real secret:

```toml
[accounts.work]
default = true
email = "you@example.com"

imap.server = "imap.example.com"
imap.sasl.plain.username = "you@example.com"
imap.sasl.plain.password.command = "printenv HIMALAYA_IMAP_PASSWORD"

smtp.server = "smtp.example.com"
smtp.sasl.plain.username = "you@example.com"
smtp.sasl.plain.password.command = "printenv HIMALAYA_SMTP_PASSWORD"
```

Calendula uses `caldav.server` and `caldav.auth.basic`. Cardamum uses `carddav.server` and `carddav.auth.basic`. Set `calendar.default` and `addressbook.default` when event and card commands should run without an id.

### Config paths

Set one of these for each CLI. Setting both the path and the body for the same CLI is an error. When neither is set, `[cli.<name>].config` in the MCPager file is used, and an empty list leaves that CLI's own search.

| CLI | Path | File contents |
| --- | --- | --- |
| himalaya | `MCPAGER_HIMALAYA_CONFIG` | `MCPAGER_HIMALAYA_CONFIG_TOML` |
| calendula | `MCPAGER_CALENDULA_CONFIG` | `MCPAGER_CALENDULA_CONFIG_TOML` |
| cardamum | `MCPAGER_CARDAMUM_CONFIG` | `MCPAGER_CARDAMUM_CONFIG_TOML` |

A path must be an existing file. A body is written to a private temp file, mode `0600`, and passed as `-c`.

## Railway

The image is one static binary for linux amd64. It contains the pinned himalaya, calendula, and cardamum binaries for that architecture. Railway builds `Dockerfile` when it is present. `railway.toml` sets the health check to `GET /health`. If the service settings do not pick that file up, set the health check path to `/health` in the dashboard. Railway calls that path with no auth header.

The service can take your own accounts when these variables are set on the service (Railway variables, not the git repo):

| Variable | Required | Value |
| --- | --- | --- |
| `PORT` | set by Railway | The process listens on `0.0.0.0:$PORT`. |
| `MCPAGER_TOKEN` | yes | Long random bearer token. |
| `MCPAGER_HIMALAYA_CONFIG_TOML` | one of path or body | Full himalaya `config.toml`. |
| `MCPAGER_CALENDULA_CONFIG_TOML` | one of path or body | Full calendula `config.toml`. |
| `MCPAGER_CARDAMUM_CONFIG_TOML` | one of path or body | Full cardamum `config.toml`. |
| `HIMALAYA_IMAP_PASSWORD`, `HIMALAYA_SMTP_PASSWORD`, and the calendar and contacts equivalents | when the configs use `printenv` | The secrets those commands print. |
| `MCPAGER_ALLOWED_ORIGINS` | no | Comma-separated browser `Origin` values. A request with no `Origin` is accepted. |

Do not commit the three TOML files. Paste each file into the matching `*_CONFIG_TOML` variable in the Railway dashboard. Those variables are not in the image.

To keep the files on disk instead, attach a volume mounted at `/data`, put the files at:

- `/data/himalaya/config.toml`
- `/data/calendula/config.toml`
- `/data/cardamum/config.toml`

and set `MCPAGER_HIMALAYA_CONFIG`, `MCPAGER_CALENDULA_CONFIG`, and `MCPAGER_CARDAMUM_CONFIG` to those paths. Leave the `*_CONFIG_TOML` variables unset.

After the deploy is healthy:

- Health check: `GET https://<your-service>/health` with no auth header. Body is `ok`.
- MCP endpoint: `POST https://<your-service>/mcp`
- Auth header: `Authorization: Bearer <MCPAGER_TOKEN>`
- Also send `Accept: application/json, text/event-stream` and `Content-Type: application/json`.

A client speaking MCP revision `2026-07-28` also sends `MCP-Protocol-Version: 2026-07-28` and `Mcp-Method` set to the JSON-RPC method. `tools/call` also sends `Mcp-Name` set to the tool name.

To run the image yourself, publish port 8080 and set `PORT=8080`. Without `PORT` the binary listens on `127.0.0.1:8080` inside the container.

`PORT` overrides the `listen` value in a config file, including the example's loopback address.

## Layout

`AGENTS.md` is the rule set for changing this server: wrap the CLIs, join accounts by name, static bearer token only, embed the pinned binaries.
