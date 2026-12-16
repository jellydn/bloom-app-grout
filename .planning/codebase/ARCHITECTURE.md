# Architecture

**Analysis Date:** 2026-12-16

## Pattern Overview

**Overall:** Split shell-UI / Go-CLI app with a tab-separated line protocol between the halves (ADR-0001 in `docs/adr/0001-bloom-shell-ui-go-cli-split.md`)

**Key Characteristics:**

- `Grout.app/app.sh` (POSIX sh for BusyBox ash) owns every screen via Bloom Script verbs; `cmd/grout-cli` owns RomM and the filesystem
- The CLI is stateless per invocation: read `config.json`, do one job, print lines (lists), percentages (downloads), or one error sentence, exit with a meaningful code
- All durable state is files on the SD card plus the RomM server; downloads are write-to-`.part` then rename, never in-place

## Layers

**Presentation (Bloom shell UI):**

- Purpose: menus, keyboard input, QR display, confirm dialogs, progress bars; translates exit codes 3/4/5 into sign-in flows
- Location: `Grout.app/app.sh`
- Contains: `sign_in`/`pair_device` (background `pair` job, `image` QR loop), `browse_platforms`/`browse_roms` paging (50/page), `bios_menu`, `folder_mapping`, `sync_saves`, `account`, `main_menu`
- Depends on: Bloom prelude verbs; `bin/arm64/grout-cli` binary contract
- Used by: Bloom, which sources the script

**CLI application:**

- Purpose: command dispatch, pairing flow, listing, downloads, mapping, save sync orchestration
- Location: `cmd/grout-cli/main.go`, `cmd/grout-cli/sync.go`
- Contains: env loading (`loadEnv`), `pair`/`login` sign-in, TSV list printers with on-card `*` markers, percent printer (holds 100 until files are in place), cut-down `humanSize`/`oneLine` helpers
- Depends on: `internal/romm`, `internal/bloom`, `internal/install`, `internal/config`
- Used by: `app.sh` only

**RomM client:**

- Purpose: every RomM REST call, with player-readable error translation
- Location: `internal/romm/client.go`, `internal/romm/pairing.go`, `internal/romm/sync.go`
- Contains: `Client` (30s request timeout, 60s download stall timeout), `Platform`/`Rom`/`Firmware` shapes, device pairing poll states, sync negotiate/upload/download/confirm
- Depends on: Go standard library HTTP only
- Used by: `cmd/grout-cli`

**Bloom layout knowledge:**

- Purpose: where things live on a Bloom card — system folders by tag, BIOS subfolders, save folders by core library name
- Location: `internal/bloom/romdirs.go`, `internal/bloom/bios.go`, `internal/bloom/saves.go`
- Contains: key→tag table (`platformTags`, keys are `fs_slug` then `slug` — see `Platform.Keys()` in `internal/romm/client.go`), `RomDirs` scan with player overrides keyed the same way, `ScanSaves`, `SaveDir` via `_system/emus/<TAG>.cfg` + `config/core_names.txt`
- Depends on: filesystem under `ROMS_PATH`/`BIOS_PATH`/`SAVES_PATH`
- Used by: `cmd/grout-cli`

**Install/download engine:**

- Purpose: put downloaded bytes into Bloom folders atomically and safely
- Location: `internal/install/install.go`
- Contains: `.part` + `WriteSynced` + rename installs, multi-file zip unpack via staging folder, zip-slip-safe `safeJoin`, BIOS filename confinement (`FirmwarePath`), `Installed` checks
- Depends on: the `Downloader`/`FirmwareDownloader` interfaces from `internal/romm`
- Used by: `cmd/grout-cli`

**Config store:**

- Purpose: persist server, token, username, device ids, and platform folder overrides between invocations
- Location: `internal/config/config.go`
- Depends on: filesystem at `$CONFIG_PATH/Grout/config.json`
- Used by: `cmd/grout-cli`

## Data Flow

**Sign-in (QR pairing, RomM 5.0+):**

1. Player types the server address on Bloom's `keyboard` (`app.sh` `sign_in`)
2. `grout-cli pair <url> <qr.png>` heartbeats, checks version >= 5, opens a device request, writes the QR PNG, prints `code<TAB>link`
3. `app.sh` shows the QR with `image ... for 5` in a loop while the background `pair` polls at the server interval
4. On approval, `pair` saves token + `device_id` to `config.json` and prints the username; `app.sh` reads the exit code via `wait`
5. Older servers exit 4 and `app.sh` falls back to `login <url> <code>` (pair-code exchange)

**Browse and download a game:**

1. `app.sh` calls `grout-cli platforms` / `roms --platform|--search --offset 0 --limit 50`
2. The CLI lists only platforms with a Bloom folder (`RomDirs.For`), marks on-card games with `* `, and prints `id<TAB>label - size` rows plus the total first line
3. On confirm, `grout-cli download <id>` fetches the full Rom record, streams content to a `.part` file printing percentages, unpacks multi-file zips in a staging folder, renames into place
4. `app.sh` pipes those percentages straight into Bloom's `progress` verb

**Save sync:**

1. `grout-cli sync --summary FILE` requires a stored `device_id` (exit 5 otherwise)
2. It lists RomM games found on the card, scans `$SAVES_PATH`, matches saves to games by stem (core folder disambiguates duplicates, newest wins per game)
3. `POST /api/sync/negotiate` in the `autosave` slot returns upload/download/conflict operations in a session
4. CLI uploads, downloads to `.part` (backing up the replaced save to `.backup/` first), confirms each download by md5, ignores `delete`, then completes the session
5. The summary file carries the sentences `app.sh` shows in a `message` screen

**State Management:**

- No in-memory state survives a command: each `grout-cli` run loads `config.json` and rescans folders (`ScanRomDirs`, `ScanSaves`) fresh. `app.sh` keeps session state in shell variables (`SERVER`, `LAST_SEARCH`, cursors) and scratch files under `/tmp/grout`.
- Config writes are atomic (tmp file + `Sync` + rename) so a power cut mid-write keeps the old sign-in.

## Key Abstractions

**Tab-separated CLI protocol:**

- Purpose: the contract between shell UI and Go engine
- Examples: `cmd/grout-cli/main.go` header comment; consumers/producers in `Grout.app/app.sh` (`id_for`, `list_items`)
- Pattern: lists print `<id>\t<label>`; labels collapse whitespace (`oneLine`), end in a parseable suffix, and are ASCII-only so any Bloom theme font renders the `-` separator

**RomDirs:**

- Purpose: answer "where do this platform's games go" from folder tags, the slug table, and player overrides
- Examples: `internal/bloom/romdirs.go` (`For`, `Automatic`, `Mapped`, `Tag`)
- Pattern: scan once per command, read-only; overrides stored in config, never created folders

**Downloader interfaces:**

- Purpose: let `internal/install` work against the two download operations it needs without importing the whole client
- Examples: `Downloader`, `FirmwareDownloader` in `internal/install/install.go`
- Pattern: small consumer-side interfaces

## Entry Points

**Bloom app entry:**

- Location: `Grout.app/app.sh`
- Triggers: Bloom sources it when the player opens Grout (accepts `APP_DIR` or the older `PAK_DIR`)
- Responsibilities: verify the binary exists, sign in if needed, run `main_menu`

**CLI entry:**

- Location: `cmd/grout-cli/main.go` `main()` → `run()`
- Triggers: every `app.sh` interaction; also runnable standalone for debugging
- Responsibilities: dispatch subcommands, map sentinel errors to exit codes 1/3/4/5

## Error Handling

**Strategy:** One readable sentence on stderr, meaning in the exit code; the shell decides what the player sees or does next

**Patterns:**

- HTTP status → sentence mapping in `StatusError.Error()` (`internal/romm/client.go`): 401 sign in again, 403 missing permission, 404 no such item, 429 wait a minute
- Sentinel errors (`errNeedLogin`, `errNoDevicePairing`, `errNeedPairing`) mapped to exit codes 3/4/5 in `main()`; wrapped with `%w` elsewhere so `errors.Is` keeps working
- `app.sh` `show_error` routes exit 3 straight back into sign-in, exit 5 offers re-pairing, anything else shows the stderr sentence in a `message` screen

## Cross-Cutting Concerns

**Logging:** Shell-side only — `log()` in `Grout.app/app.sh` timestamps command exits and errors into `Grout.app.log`. The Go binary never logs except its stderr sentence.

**Validation:** Server-sent names are untrusted: BIOS file names reject separators (`FirmwarePath`), zip entries are confined to the staging folder (`safeJoin`), and a `core_names.txt` library containing a path separator is refused (`SaveDir` in `internal/bloom/saves.go`).

**Authentication:** Bearer token from `config.json`; only `pair`/`login` run without a valid sign-in. Folder mappings deliberately survive re-sign-in (they describe the card, not the account).

---

_Architecture analysis: 2026-12-16_
