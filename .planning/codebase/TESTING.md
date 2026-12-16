# Testing Patterns

**Analysis Date:** 2026-12-16

## Test Framework

**Runner:**

- Go `testing` (stdlib) — co-located `*_test.go` files; no external test framework or assertion library
- Custom POSIX sh harness for the shell half: `test/run.sh` runs `test/app.test.sh` under each available shell (`busybox sh`, then `dash`, falling back to `sh`)
- Config: none needed; `make test` is the single entry point, CI (`.github/workflows/ci.yml`) installs busybox/dash/shellcheck/zip first

**Assertion Library:**

- None — plain `if got != want { t.Errorf(...) }` in Go; `check()`/`saw()` helpers comparing transcripts in the shell harness

**Run Commands:**

```bash
make test                               # Go tests, then shell tests (all available shells)
make check                              # make lint (go vet + shellcheck) + make test
go test ./...                           # Go tests only
go test ./cmd/grout-cli/ -run TestPair  # one CLI flow
./test/run.sh                           # shell tests only
```

## Test File Organization

**Location:**

- Co-located for Go: `cmd/grout-cli/main_test.go` (781 lines, the main suite), `internal/bloom/romdirs_test.go`, `internal/install/install_test.go`
- Separate for shell: `test/app.test.sh` drives the real `Grout.app/app.sh` against `test/stubs/`

**Naming:**

- Go: `Test<Thing><Behaviour>` (`TestPairShowsQRWaitsForApprovalAndSignsIn`, `TestSyncNeedsAPairedDevice`, `TestPlatformsSharingASlugKeepTheirOwnFoldersAndNames`, `TestZipEntryOutsideFolderIsRefused`)
- Shell: one scripted session per `run_app "..." answers...` case, asserted with `check`/`saw` on the stub transcript

**Structure:**

```
cmd/grout-cli/main_test.go   # stubRomM HTTP server + command tests
internal/bloom/romdirs_test.go
internal/install/install_test.go
test/
  run.sh                     # shell selection + fallback
  app.test.sh                # ~50 scripted app.sh sessions
  stubs/                     # list, keyboard, confirm, message, image,
                             # progress, notify, _next, grout-cli (fake binary)
```

## Test Structure

**Suite Organization:**

```go
// cmd/grout-cli/main_test.go — a stub RomM server answers the real endpoints
type stubRomM struct {
	*httptest.Server
	romsQueries  []string
	content      map[int][]byte
	version      string
	pollAnswers  []string          // device-token answers in order; "" = approved
	pairings     []map[string]any  // observed pairing requests
	syncOperations string          // JSON list negotiate answers with
	negotiations []map[string]any
	uploads      []*http.Request
	saveContent  map[int][]byte
	confirms     []map[string]any
	completions  []map[string]any
}
```

**Patterns:**

- Setup: `newStubRomM(t)` spins an `httptest.Server` (version `5.0.0`, one game per shape: single-file, multi-file zip) and refuses authenticated calls without the stub token; `pollWait` is replaced so pairing polls instantly; env points `GROUT_CONFIG`/`ROMS_PATH`/etc. at `t.TempDir()` trees
- Teardown: `t.TempDir()` cleanup; the shell harness uses a trap to `rm -rf` its mktemp root
- Assertion: exact stdout lines, exit behaviour via returned sentinel errors, files on disk (downloaded ROM contents, `.backup/` copies), and requests the stub observed (pairing scopes, negotiations, uploads)

## Mocking

**Framework:** Hand-rolled stubs only — no mocking library. Two seams:

**Patterns:**

```go
// Go side: a real HTTP server speaking RomM's shapes (cmd/grout-cli/main_test.go)
mux.HandleFunc("GET /api/roms", ...)        // records romsQueries
mux.HandleFunc("POST /api/auth/device/token", ...) // polls: pending, pending, approved
```

```sh
# Shell side: stub Bloom verbs + fake grout-cli consume QUEUE answers and
# append every call to $TRANSCRIPT (test/app.test.sh, test/stubs/grout-cli)
```

**What to Mock:**

- The RomM server (`stubRomM`) — never a live server; script its version, poll answers, and sync operations per test
- Bloom's verbs and the `grout-cli` binary for shell tests — `app.sh` itself always runs for real

**What NOT to Mock:**

- The filesystem: tests use real temp directories, real FAT-style `.part` files, real zips, real renames
- `app.sh` logic: no reimplementation of shell behaviour in Go tests, and vice versa

## Fixtures and Factories

**Test Data:**

```go
content: map[int][]byte{
	1: []byte("pokemon-emerald-rom"),
	3: zipBytes(t, map[string][]byte{"Game (Disc 1).cue": []byte("cue1"), ...}),
}
```

- `zipBytes(t, files)` builds multi-file ROM fixtures in-memory; `stubRomM` fields (`version`, `pollAnswers`, `syncOperations`, `saveContent`) are set per test before the run
- Shell fixtures: fake-device state files under `$FAKE`, scripted player answers as `$QUEUE` lines in `test/app.test.sh`

**Location:**

- Inline in the test files above; stub verb scripts live in `test/stubs/`. No shared fixtures directory.

## Coverage

**Requirements:** None enforced — no coverage tooling in `Makefile` or CI

**View Coverage:**

```bash
go test -cover ./...   # available manually, not in CI
```

## Test Types

**Unit Tests:**

- `internal/bloom/romdirs_test.go` (tag lookup + overrides + missing root) and `internal/install/install_test.go` (failed download keeps old copy; zip slip refused) are the only pure unit tests
- `internal/romm` and `internal/config` have no direct test files — they are covered through the CLI suite

**Integration Tests:**

- `cmd/grout-cli/main_test.go` runs the real `run()` dispatch against `stubRomM` over real HTTP: login/pair flows, platform and rom listing, single- and multi-file downloads, BIOS (including subfolder and unsafe-name refusal), folder mapping, and save sync (negotiate → upload/download → `.backup/` → confirm → complete)

**E2E Tests:**

- `test/app.test.sh` is the off-device E2E: full player sessions through the real `app.sh` with stubbed Bloom verbs and a fake `grout-cli`, run under BusyBox ash and dash in CI
- True on-device E2E does not exist; the unverified behaviours are listed in README "Known limitations"

## Common Patterns

**Async Testing:**

```go
// pollWait is a package var so tests can make pairing polls instant
// (cmd/grout-cli/main.go); the shell harness sets GROUT_APPROVAL_WAIT=1
// and GROUT_QR_SECONDS=3 for the same reason (test/app.test.sh)
```

**Error Testing:**

- Wrong pair code, revoked token (401 → exit 3), declined pairing, old-server pairing (exit 4), sync without a device (exit 5), and unsafe BIOS/zip names are all first-class cases with exact stderr-sentence assertions

---

_Testing analysis: 2026-12-16_
