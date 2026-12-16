# Coding Conventions

**Analysis Date:** 2026-12-16

## Naming Patterns

**Files:**

- Go: topic-named lowercase files in the package directory (`client.go`, `romdirs.go`, `saves.go`); tests as `<topic>_test.go` beside the code, except the big CLI suite in `cmd/grout-cli/main_test.go`
- Shell: `app.sh` is the Bloom entry name; test harness is `test/run.sh` + `test/app.test.sh`; stubs are named after the Bloom verb they fake (`test/stubs/list`, `test/stubs/keyboard`, …)

**Functions:**

- Exported: PascalCase verbs/nouns (`ScanRomDirs`, `ExchangePairCode`, `SupportsDevicePairing`)
- Unexported: camelCase (`loadEnv`, `newPercentPrinter`, `writeQR`)
- Test hooks are package vars, not parameters (`pollWait` in `cmd/grout-cli/main.go`, replaced in tests)

**Variables:**

- Sentinel errors: `errNeedLogin`, `errNoDevicePairing`, `errNeedPairing` (unexported), `ErrPairingPending` etc. (exported in `internal/romm/pairing.go`)
- Exit codes are named constants grouped at the top of `cmd/grout-cli/main.go` (`exitError=1`, `exitNeedLogin=3`, `exitNoDevicePairing=4`, `exitNeedPairing=5`) and mirrored as shell constants in `Grout.app/app.sh` (`EXIT_NEED_LOGIN` …)
- Env-path struct fields are plain (`configFile`, `romsPath` in `env`)

**Types:**

- PascalCase nouns (`Config`, `RomDirs`, `SyncPlan`, `cardGame`); JSON tags use RomM's snake_case names verbatim (`platform_fs_slug`, `fs_name_no_ext`)

## Code Style

**Formatting:**

- `gofmt` (default settings; tabs, no custom config in repo)
- Shell: POSIX `sh` only — no bashisms, because Bloom runs BusyBox ash. `shellcheck -s sh` enforces it.

**Linting:**

- `go vet ./...` + `shellcheck -s sh Grout.app/app.sh test/run.sh test/app.test.sh test/stubs/*` via `make lint`
- No golangci-lint, ESLint, or formatter config files; vet + shellcheck are the whole gate, run by `make check` locally and in CI

## Import Organization

**Order:**

1. Standard library group
2. Blank line, then external (`rsc.io/qr`) — including the blank import `_ "golang.org/x/crypto/x509roots/fallback"` with its explanatory comment in `cmd/grout-cli/main.go`
3. Blank line, then internal packages (`github.com/jellydn/bloom-app-grout/internal/...`)

**Path Aliases:**

- None. Packages are imported by their real paths; the module path is the full repo path.

## Error Handling

**Patterns:**

- User-facing errors are single sentences a player can read, returned as `error` and printed once to stderr by `main()` — never stack traces, never log-plus-return duplicates
- Wrapping uses `%w` so sentinel checks survive: `errors.Is(err, errNeedLogin)`, `romm.IsUnauthorized(err)`, `errors.As` for `*StatusError`
- HTTP failures are translated at the boundary: `StatusError.Error()` in `internal/romm/client.go` maps 401/403/404/429 to plain sentences; connection failures become `could not reach the server: ...`
- Missing optional state is not an error: a missing `config.json`, roms root, or saves root loads as empty (`internal/config/config.go`, `ScanRomDirs`, `ScanSaves`)
- In `app.sh`, every `grout-cli` failure routes through `show_error "$cli_rc"`, which branches on the exit code (3 → re-sign-in, 5 → offer re-pairing, else show the sentence)

## Logging

**Framework:** None in Go. Shell `log()` in `Grout.app/app.sh` only.

**Patterns:**

- `app.sh` logs lifecycle events with timestamps to `$LOGS_PATH/Grout.app.log`: start line with resolved paths, `grout-cli <cmd> exited <rc>`, and the first lines of any error
- Go code stays silent apart from the one stderr sentence; progress is data (percentages on stdout), not logging

## Comments

**When to Comment:**

- Comments explain why, not what — they are extensive and load-bearing: package docs state the constraint (e.g. the bare `grout` module path in `internal/romm/client.go`), function docs state invariants (`WriteSynced` and FAT power cuts), and surprising lines carry their reason inline (the RGBA alpha trick in `writeQR`, the 99-percent holdback in `newPercentPrinter`)
- The `grout-cli` header comment in `cmd/grout-cli/main.go` is the protocol spec; keep it in sync with behaviour

**JSDoc/TSDoc:**

- Not applicable (no TypeScript). Go doc comments follow the standard: full sentences on exported symbols.

## Function Design

**Size:** Command handlers in `cmd/grout-cli/main.go` run long (`pair` ~75 lines, `listRoms` ~40) but are single-purpose and linear; `syncSaves` in `cmd/grout-cli/sync.go` (~100 lines) delegates per-operation helpers (`downloadSave`, `backupSave`, `matchSaves`)

**Parameters:** Context first (`ctx context.Context`), then the loaded `env`/`cfg` values, then args slice, then `out io.Writer` — see `listPlatforms`, `downloadBios`

**Return Values:** `(value, error)` pairs; "(value, bool)" for lookups that can miss without being wrong (`RomDirs.Mapped`, `pickGame`)

## Module Design

**Exports:** Only what `cmd/grout-cli` needs; everything else is unexported. `internal/config.Config` fields are exported for JSON but the package surface is `Load`/`Save`/`SignedIn`.

**Barrel Files:** None (Go has no barrels). Cross-package seams are small consumer-defined interfaces: `Downloader` and `FirmwareDownloader` in `internal/install/install.go`.

---

_Convention analysis: 2026-12-16_
