# MCPager

One static binary that serves MCP over stateless Streamable HTTP and wraps the Pimalaya CLIs `himalaya`, `calendula`, and `cardamum`. It also embeds `ortie` and puts that binary on `PATH` so a calendar account can run it for an OAuth access token. `ortie` is not a tool.

Accounts are joined by name. `[accounts.work]` in each CLI's own config is the same account. The server does not speak IMAP, CalDAV, or CardDAV. It runs the pinned CLIs.

`list_accounts` includes `description` when this server's config sets `[accounts.<name>].description` for that name. The field is documented in `config.example.toml`. An account with no description is still listed, and a description does not create an account.

The server prompt is built at startup: general guidance, then the `instructions` string from the config (or `MCPAGER_INSTRUCTIONS`, which replaces it), then one line per account with its domains and description. Put account routing there, for example which account is work mail:

```text
MCPAGER_INSTRUCTIONS='Work mail means work-pinely. personal is only for private mail. work-marketmaking is the rare Russian work account.'
```

Auth is the `MCPAGER_TOKEN` environment variable, sent as `Authorization: Bearer`. There is no OAuth. The example config has no secrets. Do not commit a CLI config, a password, or a token.

## Tools

Each tool runs that CLI with `--json` and `-a <account>`. Every tool except `list_accounts` requires `account`. Config paths set below are repeated `-c` flags.

| Tool | Command |
| --- | --- |
| `list_accounts` | `account list` on all three, joined by name, plus `description` from this config when set |
| `list_email_folders` | `himalaya mailbox list` |
| `list_emails` | `himalaya envelope list`, 10 per page unless `pageSize` is set. Each email is `id`, `date`, `subject`, `from` (or `to`) as `Name <address>` strings, and `flags` as names |
| `read_email` | `himalaya message read`. Returns the text body cut at `maxChars` (default 20000, `0` for all) and marked `truncated`; `html` only with `includeHtml`; an HTML-only email gets text converted from its HTML (`textFromHtml`). Set `attachments` to also return each file's `filename` and base64 `data`. Clients do not fetch a URL in that result, so the bytes stay inline |
| `search_emails` | `himalaya envelope search`, with `sort` as `--sort`, 10 per page unless `pageSize` is set, and the same compact emails |
| `send_email` | `himalaya message compose --send`, or `himalaya message reply --send` when `replyTo` is set, with `replyToFolder` as `--mailbox` and `replyAll` as `--all`. `attachments` take `filename`, `mime`, and base64 `data`, or an `http` or `https` `url` |
| `forward_email` | `himalaya message forward --send`, with `noAttachments` as `--no-attachments` |
| `mark_email` | `himalaya flag add` for `add` and `himalaya flag remove` for `remove`, with every id at once |
| `delete_email` | `himalaya message delete` with every id at once |
| `move_email` | `himalaya message move` with every id at once |
| `list_calendars` | `calendula calendar list` |
| `list_events` | `calendula event list` |
| `get_event` | `calendula event read` |
| `search_events` | `calendula event search` |
| `create_event` | `calendula event add` |
| `update_event` | `calendula event update` |
| `delete_event` | `calendula event delete` |
| `list_address_books` | `cardamum addressbook list` |
| `list_contacts` | `cardamum card list` |
| `update_contact` | `cardamum card update` |

`list_accounts` keeps a name that appears in only one file. The other domains are null.

Mail and calendar commands run on supervised sessions, one long-running process each. Mail keeps up to three per account, so a slow search does not hold up a list or a read; calendar keeps one. Only one session of an account starts at a time. A call waits for a free session within its own deadline, so a call that gives up while waiting has sent nothing. A command is sent only when the process is still running, the previous command has finished, the last command did not drop the client, and the session ran a command in the last 4 minutes. Otherwise that process is killed and a new one starts, which also replaces a connection a network may have dropped while idle. Sessions idle that long are also closed in the background. Sends always run as their own process with fresh connections.

The deadline starts when the call arrives: 60 seconds for a read, 120 seconds for a search or a write. A command still running then is killed. A read whose process ended without an answer, or that hit a connection error on a session that had worked before, is sent once more on a new process. A write is never sent again. A connection error is always returned as an error and never cached; an error about the request itself, such as an unknown message id, keeps the session. Error text says whether a retry is safe.

Folder lists are cached for 10 minutes. Message lists, searches, and reads that do not mark the message seen are cached for 60 seconds, by account, folder, and page, and a search also by its query and sort. Errors and attachment bytes are not cached. A folder change drops that account's folder cache. A flag change, move, delete, or send drops that account's list and search cache, and a write drops the cached read of the message it touches. Contacts commands start a new process each time, with a 60 second deadline for reads and 120 for writes.

Each tool call logs one line with its method, tool, status, and duration, plus `wait` (time waiting for a free session), `cold` (sessions started), `idle` (longest idle time of a reused session), and `retry`. Arguments, results, and error text are never logged.

## Build

Requires Go 1.25 or newer, Python 3, and network access to GitHub to download the pinned CLI archives.

```text
make build
```

That runs `scripts/fetch-clis.py`, which checks each tarball against `build/clis.lock.json`, then:

```text
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/mcpager ./cmd/mcpager
```

The pinned CLI binaries for this machine are embedded, including `ortie`. They are not committed. `make build` with `GOOS=linux GOARCH=amd64` embeds the linux amd64 builds.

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

Each MCP request logs one line when it finishes:

```text
mcp request method=tools/call tool=read_email status=ok duration=1.204s
```

`method` is the JSON-RPC method. `tool` is set for `tools/call`. `status` is `ok`, `error`, `canceled`, or `timeout`. A tool call still running after 3 seconds logs the same fields with `status=slow`, so a client that then cancels `/mcp` still names the tool. Arguments, results, error text, headers, and the bearer token are not logged.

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

## Docker

The image is one static linux/amd64 binary with the pinned CLIs embedded, including `ortie`. It serves plain HTTP on `0.0.0.0:8080` (`config.docker.toml`). It does not terminate TLS. It does not install `pass` or GnuPG. `ortie` reads its own config from the usual XDG path. This server does not pass that file as a flag, because the calendar CLI starts `ortie` itself.

```text
docker build -t mcpager .
docker run --rm -p 8080:8080 \
  -e MCPAGER_TOKEN='replace-with-a-long-random-token' \
  -e MCPAGER_HIMALAYA_CONFIG=/cli/himalaya.toml \
  -e MCPAGER_CALENDULA_CONFIG=/cli/calendula.toml \
  -e MCPAGER_CARDAMUM_CONFIG=/cli/cardamum.toml \
  -v "$PWD/private:/cli:ro" \
  mcpager
```

`private/` holds the three CLI configs and is not part of the image. The `*_CONFIG_TOML` variables are the other way to pass those files: the process writes each body to a temp file. Set the passwords with `printenv`, as above, in the same `docker run`.

- `GET http://127.0.0.1:8080/health` returns `ok` and needs no token.
- `POST http://127.0.0.1:8080/mcp` with `Authorization: Bearer <MCPAGER_TOKEN>`, `Accept: application/json, text/event-stream`, and `Content-Type: application/json`.

A client speaking MCP revision `2026-07-28` also sends `MCP-Protocol-Version: 2026-07-28` and `Mcp-Method` set to the JSON-RPC method. `tools/call` also sends `Mcp-Name` set to the tool name.

To reach the server from outside the machine later, point cloudflared or a similar tunnel at `http://127.0.0.1:8080`. The process stays plain HTTP.

## Published image

GitHub Actions builds this Dockerfile and pushes it to `ghcr.io/carrysauce/mcpager`. Pull requests only build the image. A push to `main` publishes `latest` and the commit SHA. A version tag publishes that version and opens a GitHub Release.

Tag the commit you want, usually the tip of `main`:

```text
git checkout main
git pull
git tag v0.1.0
git push origin v0.1.0
```

That push publishes `ghcr.io/carrysauce/mcpager:v0.1.0`, plus `0.1.0`, `0.1`, `0`, and `latest`, and creates the release. Pull it with:

```text
docker pull ghcr.io/carrysauce/mcpager:v0.1.0
```

The first push creates the package. GitHub leaves new packages private until you change them: open the package settings, set the visibility to public if the image should be pullable without logging in, and connect the package to this repository if it is not already. If the workflow is denied `packages: write`, set the repository Actions permission to read and write.

## Layout

`AGENTS.md` is the rule set for changing this server: wrap the CLIs, join accounts by name, static bearer token only, embed the pinned binaries.
