# Codebase Structure

**Analysis Date:** 2026-12-16

## Directory Layout

```
bloom-app-grout/
├── Grout.app/                 # The Bloom app bundle shipped to the handheld
│   ├── app.sh                 # All screens (POSIX sh, sourced by Bloom)
│   ├── desc.txt               # One line for Bloom's Apps list
│   ├── icon.png               # 90x90 app icon
│   └── bin/arm64/grout-cli    # Built binary (gitignored, made by `make build`)
├── cmd/grout-cli/             # CLI entry point and command handlers
│   ├── main.go                # Dispatch, pairing, lists, downloads, mappings
│   ├── sync.go                # Save sync orchestration
│   └── main_test.go           # httptest stub RomM + end-to-end CLI tests
├── internal/
│   ├── romm/                  # RomM REST client, device pairing, sync API
│   │   ├── client.go
│   │   ├── pairing.go
│   │   └── sync.go
│   ├── bloom/                 # Bloom card layout: folders, BIOS dirs, saves
│   │   ├── romdirs.go         # key(fs_slug/slug)->tag table, RomDirs scan, overrides
│   │   ├── romdirs_test.go
│   │   ├── bios.go            # BIOS subfolder exceptions
│   │   └── saves.go           # Save scanning, core library resolution
│   ├── install/               # Atomic downloads into Bloom folders
│   │   ├── install.go
│   │   └── install_test.go
│   ├── picture/               # 8-bit RGBA PNG conversion (QR code, cover art)
│   │   └── picture.go
│   └── config/                # config.json load/save (atomic)
│       └── config.go
├── test/                      # Off-device shell tests for app.sh
│   ├── run.sh                 # Runs app.test.sh under busybox sh and dash
│   ├── app.test.sh            # Scripted player sessions against stubs
│   └── stubs/                 # Fake Bloom verbs + fake grout-cli
├── docs/
│   ├── adr/                   # 0001-0006 architecture decision records
│   ├── research.md            # Bloom/RomM research findings behind the design
│   └── screenshots/           # Terminal captures of grout-cli against a real RomM
├── .planning/codebase/        # This codemap (committed, like other jellydn repos)
├── .github/workflows/ci.yml   # CI check + tag-triggered release
├── Makefile                   # build/test/lint/check/release/push/clean
├── go.mod / go.sum            # Go 1.26 module, 2 dependencies
├── renovate.json              # Dependency update config
├── LICENSE                    # MIT (Copyright 2026 Dung Huynh Duc)
└── README.md
```

## Directory Purposes

**`Grout.app/`:**

- Purpose: the exact folder copied to `/mnt/SDCARD/_system/apps/Grout.app/` on the handheld
- Contains: `app.sh`, `desc.txt`, `icon.png`, and (after `make build`) `bin/arm64/grout-cli`
- Key files: `Grout.app/app.sh`

**`cmd/grout-cli/`:**

- Purpose: the headless half of the app — everything `app.sh` asks for
- Contains: command handlers and the pairing/sync flows
- Key files: `cmd/grout-cli/main.go` (protocol documented in its header comment), `cmd/grout-cli/sync.go`

**`internal/romm/`:**

- Purpose: RomM REST client — the only place that knows RomM URLs and shapes
- Contains: heartbeat/auth, platforms/roms/firmware, downloads, device pairing, sync negotiate client
- Key files: `internal/romm/client.go`, `internal/romm/pairing.go`, `internal/romm/sync.go`

**`internal/bloom/`:**

- Purpose: Bloom's on-card layout rules (folders by tag, BIOS placement, save folders)
- Contains: the slug→tag table, folder scanning, save scanning
- Key files: `internal/bloom/romdirs.go`, `internal/bloom/saves.go`, `internal/bloom/bios.go`

**`internal/install/`:**

- Purpose: moving downloaded bytes into Bloom folders safely
- Contains: `.part` downloads, synced writes, zip extraction with confinement
- Key files: `internal/install/install.go`

**`internal/config/`:**

- Purpose: the one JSON file that persists between runs
- Contains: `Config` struct, atomic `Load`/`Save`
- Key files: `internal/config/config.go`

**`test/`:**

- Purpose: prove `app.sh` works without a handheld, by stubbing Bloom's verbs and the binary
- Contains: harness, scripted sessions, per-verb stub scripts
- Key files: `test/run.sh`, `test/app.test.sh`, `test/stubs/grout-cli`

## Key File Locations

**Entry Points:**

- `Grout.app/app.sh`: sourced by Bloom; all UI
- `cmd/grout-cli/main.go`: `main()` → `run()` dispatch for all subcommands

**Configuration:**

- `internal/config/config.go`: `Config` shape and atomic persistence
- `Makefile`: `ARCH`, `PUSH_APPS_DIR`, all build/test/release logic
- `go.mod`: Go version (CI reads it) and the two dependencies

**Core Logic:**

- `internal/romm/client.go`: HTTP calls, timeouts, error translation
- `internal/bloom/romdirs.go`: platform→folder resolution
- `cmd/grout-cli/sync.go`: save matching and sync execution

**Testing:**

- `cmd/grout-cli/main_test.go`: stub RomM server (`stubRomM`) + command tests
- `test/app.test.sh`: scripted `app.sh` sessions under `test/stubs/`

## Naming Conventions

**Files:**

- Go: lowercase package directory, files named for their topic (`romdirs.go`, `pairing.go`); tests co-located as `<thing>_test.go`
- Shell: `app.sh` (Bloom convention), `run.sh`, `app.test.sh`; verb stubs named after the verb (`list`, `keyboard`, `progress`, …) in `test/stubs/`
- ADRs: `docs/adr/NNNN-kebab-case-title.md`

**Directories:**

- `cmd/<binary>/` for entry points, `internal/<domain>/` for packages — standard Go layout
- The app bundle keeps Bloom's `<Name>.app/` shape with the binary at `bin/arm64/`

## Where to Add New Code

**New Feature:**

- Primary code: a new handler in `cmd/grout-cli/main.go` (or `sync.go` for sync work) plus a screen/function in `Grout.app/app.sh`; register it in the `run()` switch and its usage string
- Tests: a case in `cmd/grout-cli/main_test.go` against `stubRomM`, and a scripted session in `test/app.test.sh`

**New Component/Module:**

- Implementation: new `internal/<domain>/` package only if the concern is not RomM, Bloom layout, install, or config; keep the CLI protocol (ADR-0001) as the boundary

**Utilities:**

- Shared helpers go in the owning `internal/` package (e.g. path rules in `internal/bloom`); one-off formatting helpers stay in `cmd/grout-cli/main.go` (`oneLine`, `humanSize`)

**New RomM endpoint:**

- `internal/romm/client.go` (or `pairing.go`/`sync.go` for those flows), then a CLI command, then the shell screen

**New platform/tag mapping:**

- One row in `platformTags` in `internal/bloom/romdirs.go`; a test in `internal/bloom/romdirs_test.go`

## Special Directories

**`Grout.app/bin/`:**

- Purpose: built `grout-cli` for the handheld
- Generated: Yes (`make build`)
- Committed: No (`.gitignore`)

**`dist/`:**

- Purpose: `Grout.app.zip` release assembly
- Generated: Yes (`make release`)
- Committed: No (`.gitignore`)

**`.planning/codebase/`:**

- Purpose: this codemap
- Generated: Yes (codemap skill)
- Committed: Yes

**`docs/adr/`:**

- Purpose: architecture decision records
- Generated: No (hand-written, skill template)
- Committed: Yes

---

_Structure analysis: 2026-12-16_
