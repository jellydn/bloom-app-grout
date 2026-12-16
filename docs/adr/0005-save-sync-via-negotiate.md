# 5. Sync battery saves with RomM's negotiate protocol, never deleting

Date: 2026-12-16

## Status

Accepted

## Context

Bloom keeps battery saves at `$SAVES_PATH/<library>/<game>.srm` (or `.sav`), where `<library>` is the libretro core's own `library_name` (such as `gpSP`), not the `.so` name. That name is only known once Bloom has loaded the core, recorded as `<core>=<library>` lines in `config/core_names.txt`; a system's default core is named in `_system/emus/<TAG>.cfg`. Save states are not battery saves and are out of scope.

RomM 5.0 exposes a device sync API: the device posts the saves it holds with content hashes to `/api/sync/negotiate`, the server answers with one operation per save (`upload`, `download`, `conflict`, `delete`, `no_op`) inside a session, and the device completes the session with counts. Saves pair on `(rom, slot)`; other Grout clients use the `autosave` slot.

## Decision

Implement sync in `cmd/grout-cli/sync.go` over `internal/romm/sync.go`:

- Require a QR-paired device: sync names RomM's `device_id` on every call, so a code sign-in (no device) exits `5` before doing anything.
- Find the games on the card by listing RomM roms and checking `install.Installed` in each platform's Bloom folder, then match saves to games by file-name stem. When two systems hold a game of the same name, the save's core folder (`bloom.SaveDir`) disambiguates; when a game was played on two cores, the most recently modified save speaks for the slot.
- Post md5 `content_hash` values in the fixed `autosave` slot, scoped to the on-card rom ids (capped at RomM's `MaxSyncRomIDs` of 500).
- Carry out the server's plan: upload with the hash and session id (a `409` means the server gained a newer save meanwhile — count it as a conflict for next time), download to a `.grout-save.part` file and confirm with the written hash, and close the session with completed/failed counts.
- Never act on `delete`: a battery save holds hours of play, and removing it is the player's call, not a sync's. Never overwrite a conflicting save either: conflicts are reported ("pick which to keep in RomM, then sync again") and left untouched.
- Before a download replaces a save, copy the old one to a timestamped file under `.backup/` in the same folder. A game whose core has never run has no known `<library>` folder yet; its download is skipped and reported as "waiting for a first play", not guessed.

## Consequences

### Positive

- Sync is server-arbitrated and idempotent: a download cut off before `ConfirmSave` is simply offered again next time (`optimistic=false`).
- The failure mode is conservative everywhere it matters — no deletes, no conflict overwrites, a backup before every replace.

### Negative

- Sync needs the full round trip (list every game on the card, negotiate, transfer) before the progress bar can mean anything; there is no quick incremental mode.
- A brand-new game cannot receive a server save until it has been started once on this card, because only Bloom knows its core's library name until then.
- Name-stem matching is heuristic: a renamed ROM file or two same-named games on cores Bloom has not recorded yet will not sync, by design rather than by accident.
