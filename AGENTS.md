# MCPager

Remote MCP server that wraps three Pimalaya CLIs and embeds Ortie beside them. Read this before adding tools.

## What this server is

One static Go binary. It embeds pinned release builds of:

- `himalaya` for email (`pimalaya/himalaya` v3.0.0)
- `calendula` for calendars (`pimalaya/calendula` v1.0.0)
- `cardamum` for contacts (`pimalaya/cardamum` v1.0.0)
- `ortie` for OAuth access tokens (`pimalaya/ortie` v3.1.0)

Those names are the real repositories. Wrap himalaya, calendula, and cardamum. Do not reimplement IMAP, SMTP, JMAP, CalDAV, CardDAV, Google, or Microsoft APIs. Do not vendor their source trees. Do not proxy `himalaya mcp`, `calendula mcp`, `cardamum mcp`, or `ortie mcp`. Those are per-CLI stdio servers. This process is the remote server.

`ortie` is not an MCP tool. The process extracts it into the same directory as the other binaries and puts that directory first on `PATH` for every CLI it runs, so a config command named `ortie` is this binary. The pinned calendula v1.0.0 build includes the `gcal` backend (`calendula v1.0.0 +gcal`). A gcal account's token command is what prints the access token; the command for this server is `ortie token show`. That stdout must never be a tool result. Do not add a tool that runs `ortie`. Do not bundle `pass` or GnuPG. Ortie loads its own config file. Do not pass it `-c`: calendula spawns `ortie`, and this server's config flags do not reach that child.

## Accounts

The join key is the account name. The same string in each CLI's own config, for example `work` or `personal`, is one account.

Each CLI loads its own file. They do not share one TOML file.

- himalaya: `$XDG_CONFIG_HOME/himalaya/config.toml`, then `$HOME/.config/himalaya/config.toml`, then `$HOME/.himalayarc`
- calendula: `$XDG_CONFIG_HOME/calendula/config.toml`, then `$HOME/.config/calendula/config.toml`, then `$HOME/.calendularc`
- cardamum: `$XDG_CONFIG_HOME/cardamum/config.toml`, then `$HOME/.config/cardamum/config.toml`, then `$HOME/.cardamumrc`

`[accounts.<name>]` is the account. `default = true` is the CLI default when `-a` is omitted. `pimdir.account` is a name inside a pimdir store, not the join key.

List every account (the list command prints every block; it does not filter on `-a`):

```text
himalaya --json account list
calendula --json account list
cardamum --json account list
```

Run one operation on one account:

```text
himalaya --json -a work envelope list
calendula --json -a work event list
cardamum --json -a work card list
```

Pass `--json`. Pass `-a <name>`: every tool except `list_accounts` requires `account`, so no call falls through to a CLI default. When MCPager config sets `[cli.<name>].config`, pass those paths as repeated `-c` flags, first path first. Leave them empty to use the CLI default search. The JSON list shape is `{"accounts":[{"name","default","backends","notBuilt"}]}`.

`list_accounts` adds `description` from `[accounts.<name>].description` in the MCPager config when that string is set. The field is documented in `config.example.toml`. An account with no description is still listed. A description does not create an account, and it is not read from the CLI configs.

A name present in only one CLI is still that account. The other domains are absent.

## Transport and auth

Streamable HTTP, MCP revision `2026-07-28`, stateless. Endpoint default `/mcp`. POST only. Do not add the legacy SSE transport.

Auth is a static bearer token and nothing else. No OAuth.

- Token: environment variable `MCPAGER_TOKEN`
- Header: `Authorization: Bearer <token>`
- Do not put the token, a password, or a CLI secret in a config file
- `allowed_origins` rejects a browser `Origin` that is not listed. Missing `Origin` stays allowed

The Go handler is `mcp.NewStreamableHTTPHandler` with `Stateless: true` and `JSONResponse: true` (`github.com/modelcontextprotocol/go-sdk` v1.8.0). Do not import the SDK's OAuth packages.

Each MCP request logs one line when it finishes: method, tool name for `tools/call`, status (`ok`, `error`, `canceled`, `timeout`), and duration. A tool call also logs its session work from `cli.Stats`: `wait` (time waiting for a free session), `cold` (sessions started), `idle` (longest idle time of a reused session), and `retry` (reads sent again). A tool call still running after a few seconds (`SlowToolAfter`, 3s) logs the same fields with status `slow`. Do not log arguments, results, error text, headers, or the bearer token. Those can contain mail, attachment bytes, and account secrets.

## Embed pinned binaries

Versions, URLs, sizes, and sha256 live in `build/clis.lock.json`. `scripts/fetch-clis.py` copies that file to `internal/cli/lock/clis.lock.json` (embedded for the version check), downloads the tarball for this `GOOS`/`GOARCH`, checks the hash, and extracts the binary into `internal/cli/bin/`. `go:embed` embeds the lock copy and the pinned binaries, including `ortie`. At startup the process copies them out and runs `--version`. The printed version must match the lock or the process exits.

Do not commit `internal/cli/bin/` or `build/cache/`. Do not bump a CLI version without downloading the new asset, recording its sha256, and re-running the version check.

Asset names look like `himalaya.x86_64-linux.tgz`. Windows uses the `.tgz` whose member is `himalaya.exe`, not the `.zip`.

## Build and run

Go 1.25 or newer (the SDK's `go.mod` says `go 1.25.0`).

```text
export MCPAGER_TOKEN='replace-with-a-long-random-token'
make build
./dist/mcpager -config config.example.toml
```

`make test` fetches the CLIs, then runs `go test ./...`.

`.github/workflows/image.yml` builds the Dockerfile for linux/amd64 and pushes it to `ghcr.io`. Pushes to `main` publish `latest`. A `v*` tag also publishes that version and opens a GitHub Release. Do not put account secrets in the image.

`config.example.toml` listens on `127.0.0.1:8080`. A loopback listen accepts a non-local Host because the port is not published. `GET /health` is the unauthenticated health check. Change `listen` only when the process should be reachable off the machine, and set `allowed_origins` (or `MCPAGER_ALLOWED_ORIGINS`) for any browser client. The Docker image uses `config.docker.toml`, which listens on `0.0.0.0:8080`, and serves plain HTTP.

## Tools

Register a one-shot tool through `internal/cli.Runner.RunJSON`. Mail and calendar commands go through the supervised sessions below. Pass `--json`. Pass `-a <name>`; `withAccount` refuses an empty account. The runner prepends the repeated `-c` paths.

Descriptions, field descriptions, error text, and the server Instructions are what the model sees. Later tools must not put CLI names back into descriptions or errors (errors say mail, calendar, or contacts), and must not put flag spellings in descriptions either. Keep the command mapping in this table and in the code comments. A tool that writes is named in Instructions and gets a destructive hint. Reads and searches stay read-only.

Instructions are built once at startup by `tools.Instructions`: the built-in `baseInstructions`, then the MCPager config `instructions` string (`MCPAGER_INSTRUCTIONS` replaces it), then one line per account from `list_accounts` with its domains and description, or, when that list could not be read at startup, a line telling the client to call list_accounts first. The built-in text names no account. Which account is work mail, and any other routing, belongs in that config string or in descriptions, not in code. The built-in text tells the client to always pass account; that search_emails is slow on Gmail, so recent mail, unread mail, and an inbox listing use list_emails with a short page, and those two tools are not called for the same folder in one turn; that an email id belongs to its folder, so the folder goes with it to every later call; that read_email cuts the body at maxChars; and that an error saying it is safe to retry may be retried once, while a failed write is checked before it is sent again.

Results are trimmed for the model after the cache (`internal/tools/shape.go`). The cache keeps the CLI's full object. list_emails and search_emails default to 10 per page and return each email as id, date, subject, from (or to) as `Name <address>` strings, flags as names, and hasAttachment when asked. read_email drops `html` unless `includeHtml` is set, converts HTML to `text` when the email has no text part (`textFromHtml`), and cuts each body at `maxChars` (default 20000, zero for all) with `truncated` and the full length.

The vocabulary in that text is email, folder, event, contact, and account. Each description is one sentence. The mail CLI still says mailbox; the tool argument is folder, and it maps to the same flag. An address book is two words (`list_address_books`).

| Tool | CLI command |
| --- | --- |
| `list_accounts` | `account list` on himalaya, calendula, and cardamum, joined in `internal/accounts`. `description` is the MCPager config string for that name, when set. |
| `list_email_folders` | `himalaya mailbox list` |
| `list_emails` | `himalaya envelope list`, `--page-size=10` when the call names none |
| `read_email` | `himalaya message read`. With `attachments` set, also `himalaya attachment list` and `himalaya attachment download --stdout` for each part. The added objects are `{id, mime, filename, size, data}`, and `data` is base64. No file is written. Do not replace that with an HTTP URL: current clients do not fetch a URL from a tool result. |
| `search_emails` | `himalaya envelope search`. `sort` is `--sort` (newest-first, oldest-first, title, sender). The query description documents the field terms, `is:` flags, and relative dates the CLI accepts. |
| `send_email` | `himalaya message compose --send`. An attachment object is `filename`, `mime`, and base64 `data`, the same fields `read_email` returns. `mimeType` with `data` or `blob` is the SDK image or embedded-resource form. `url` is http or https; the server downloads it and does not send the MCP bearer or follow a redirect onto a local file. Bytes are written to a temp file, passed as `--attach`, and deleted. A server path is refused. With `replyTo`, the same flags go to `himalaya message reply --send`, which sets `In-Reply-To` and `References` from that Inbox email. `replyToFolder` is that command's `--mailbox`: ids are per folder, so a reply to an email outside Inbox must name its folder. `replyAll` is `--all`. With `replyTo`, `to` and `subject` may be omitted to answer the sender under `Re:`; a `to` given replaces the sender rather than adding to it, and the field description says so. Omit `replyTo` for a new email; then `to` is required. The subject is the caller's when set. |
| `forward_email` | `himalaya message forward --send`, as its own process like every send. `--body` is always passed, even empty, so the CLI never asks for a body on stdin. `noAttachments` is `--no-attachments`. |
| `mark_email` | `himalaya flag add` for `add` and `himalaya flag remove` for `remove`, one `--flag` per name (seen, flagged, answered, important, junk, draft), every id after `--` |
| `delete_email` | `himalaya message delete` with every id in `messageIds` |
| `move_email` | `himalaya message move` with every id in `messageIds` (`--from` is the source folder, `--to` the destination) |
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

`calendula event search` is a real command. Only a pimdir backend serves it. Do not add `calendula event agenda`; it prints a calendar grid. Do not add contact create or delete.

Mail and calendar commands for one account use a pool of supervised `repl --json` processes (`internal/cli/session.go`): up to three for mail, one for calendar. A call takes the most recently used warm session; with none free it starts one, but only one session of an account starts at a time, because its first command logs in and may refresh a token. Every start takes that login token (`beginWarm`), including a restart inside a call: a read retry, or a session that died after it was handed out. A call waits for a session within its own context and deadline, so a call that ends while it waits has written nothing and killed nothing. A command is written only when that process is running, idle, the previous command did not drop the client, the session ran a command within the last 4 minutes, and the call's context is still live. A dead process, a dropped client, a command still in progress, or a session idle for 4 minutes is killed first and a new process is started. The idle limit replaces connections a NAT, container network, or server dropped without telling either end, and a background reaper kills free sessions idle that long, so a burst does not hold server connections open for hours.

A CLI error is any JSON object with a non-empty `error`, with or without a `code`. A connection failure prints `"code":null`; it must never be returned as a result or cached. The error text is the code, the error, and its `sources`; the `backtrace` is dropped. An error with no code is a connection failure, so its text also says whether a retry is safe, on a session or a one-shot command, as a session that ended does. An error whose code is about the request (`argumentCodes` in `session.go`: message-not-found, search-invalid, and the like) keeps the session. Any other error, a code-less one above all, drops the session's client, and on a session that had already answered a command it counts as a stale connection: a read is sent once more on a new process.

Sends (`message compose`, `reply`, or `forward` with `--send`) always run as their own process, never on a session. A session kept warm by reads could hold an SMTP connection the server has since closed, and a failed send is a write that is not retried. Folder lists are cached for 10 minutes. Message lists, searches, and reads that do not mark the message seen are cached for 60 seconds, by account, folder, and page, and a search also by its query and sort. A result with an error or a non-empty errors list is not stored, and attachment bytes are not stored. A folder create, rename, or delete drops that account's folder cache. A flag change, move, delete, or send drops that account's list and search cache, and a write drops the read cache for the message it touches. The deadline starts when the call arrives, before it waits for a session: 60 seconds for a read (`isRead` in `internal/cli/run.go`), 120 seconds for a search or anything else. A command still running at the deadline is killed and its process discarded. A read whose process ended without an answer (exit, EOF, or output that is not JSON) is sent once more on a new process within the same deadline; if that retry cannot be written before the deadline, the call returns the first attempt's error, not one saying nothing was sent. A write is never sent again, and a write that timed out before it was written leaves the mail cache alone. Error text says whether a retry is safe and includes the last stderr line when a session ended; that text goes to the caller and never to the log. Contacts commands are one-shot with the same deadlines. A one-shot command that exits 3 with a result object (a partial result with an `errors` list) returns that object.

Do not proxy `himalaya mcp`, `calendula mcp`, `cardamum mcp`, or `ortie mcp`. Do not add an ortie tool. `ortie token show` prints an access token and must never be a tool result.

CLI config paths come from the environment at runtime, not from the git tree. `MCPAGER_HIMALAYA_CONFIG`, `MCPAGER_CALENDULA_CONFIG`, and `MCPAGER_CARDAMUM_CONFIG` are files. The matching `*_CONFIG_TOML` variables are file bodies written to a private temp file. Do not commit those files, and do not put a password or the bearer token in this repo.
