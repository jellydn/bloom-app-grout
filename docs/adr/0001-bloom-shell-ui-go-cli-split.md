# 1. Bloom shell UI with a Go CLI behind a tab-separated protocol

Date: 2026-12-16

## Status

Accepted

## Context

Bloom apps are POSIX shell scripts sourced by Bloom after a prelude that defines UI verbs (`list`, `keyboard`, `confirm`, `message`, `image`, `progress`, `notify`). Bloom can only run what `Grout.app/app.sh` draws. RomM, however, needs HTTP with JSON, polling, pairing, downloads, and zip handling — work a handheld shell script does badly. See `docs/research.md` for the Bloom Script findings.

## Decision

Split the app at the shell boundary:

- `Grout.app/app.sh` owns every screen. It calls Bloom verbs, keeps scratch files under `/tmp/grout`, and runs `grout-cli` for data and file work.
- `cmd/grout-cli` owns RomM and the card. Its stdout is a line protocol a POSIX shell can read: tab-separated `<id>\t<label>` rows for lists, bare percentages (0–100, one per line) for downloads to pipe into `progress`, and one readable sentence on stderr for errors.
- Exit codes carry the state the UI must act on: `3` = sign in again, `4` = server older than RomM 5.0 (use `login`), `5` = save sync needs a new QR pairing, `1` = anything else.

Key points:

- `pair` runs as one long-lived background job in `app.sh`; the first stdout line (`code<TAB>link`) is the signal to show the QR, and the exit code plus a second line (the username) end the flow.
- Every list row ends in a size or a count (`label` parsing in `app.sh` strips it back off by the exact `-` separator), so a game name can never be mistaken for one of `list`'s own keywords.
- Labels are ASCII-only and single-line (`oneLine` in `cmd/grout-cli/main.go`), so they survive any Bloom theme font.
- Platform display names are made unique and short (`platformName`/`uniqueNames` in `cmd/grout-cli/main.go`): `app.sh` finds the chosen row by its label, so two platforms RomM both calls "Arcade" (FBNeo and MAME sets sharing a slug) would always open the first. Long RomM names are shortened to fit a handheld row or a 28-character header.

## Consequences

### Positive

- The UI shell stays small and testable off-device: `test/app.test.sh` drives the real `app.sh` against stubbed Bloom verbs and a fake `grout-cli`.
- The Go half is testable against a stubbed RomM HTTP server (`cmd/grout-cli/main_test.go`) with no handheld involved.

### Negative

- The protocol is stringly-typed: a format change must be made in both `app.sh` and the Go commands, and the shell tests are the only guard.
- Long operations behind `progress` need the background-job plumbing in `cli()` / `run_download()` in `app.sh`, including the rule that no child may hold Bloom's stdout open.
