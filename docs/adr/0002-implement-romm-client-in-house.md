# 2. Implement the RomM client in-house instead of importing rommapp/grout

Date: 2026-12-16

## Status

Accepted

## Context

This app follows the RomM API shapes of `rommapp/grout` (MIT), so reusing its `romm`, `sync`, `bios`, and `cache` packages was the obvious first option. The research in `docs/research.md` checked that against the Grout source at its December 2026 head.

Grout's module path is the bare name `grout`, so no other module can import it. Its `romm` package also imports `grout/settings`, and `cache`, `saves`, and `cfw/firmware` pull in the gabagool/SDL UI stack. Vendoring or forking those packages would drag a game-engine UI dependency into a small handheld binary.

## Decision

Reimplement the small API surface this app needs in `internal/romm/`, keeping Grout's endpoint shapes and semantics:

- Session: heartbeat, current user, pair-code exchange (`internal/romm/client.go`).
- Pairing: device init/poll with RomM's 400-detail-word states (`internal/romm/pairing.go`).
- Browse/download: platforms, paged roms, firmware, and streaming content downloads with stall timeouts.
- Save sync: negotiate/upload/download/confirm/complete (`internal/romm/sync.go`).

Attribution stays in the README License section: the API shapes follow `rommapp/grout`, also MIT.

## Consequences

### Positive

- No SDL/gabagool dependency, no settings package semantics to adopt, and a static binary small enough for a Bloom app folder.
- The surface is exactly what the handheld needs — 361 of the 600-ish lines in `internal/romm` are the client core, the rest pairing and sync.

### Negative

- Upstream Grout changes must be tracked by hand; there is no `go get` upgrade path.
- Where RomM's API moves, this client moves late — the pairing and sync shapes are pinned to RomM 5.0-era behaviour and guarded only by the stub server in `cmd/grout-cli/main_test.go`.
