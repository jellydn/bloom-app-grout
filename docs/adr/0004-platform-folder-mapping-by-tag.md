# 4. Map RomM platforms to Bloom folders by tag, with stored overrides

Date: 2026-12-16

## Status

Accepted

## Context

Bloom ships one ROM folder per system it can run, named `<Name> (<TAG>)` such as `roms/Game Boy Advance (GBA)`. The tag in brackets picks the emulator; the name is only for people and may be renamed. RomM platforms carry slugs (`gba`, `genesis`) that do not match Bloom folder names, several RomM platforms share one Bloom core (Famicom Disk System on the Famicom core), and some systems exist under regional twin tags (`GEN` and `MD`).

A download therefore needs a folder decision per platform. Choosing wrong is worse than choosing nothing: a game outside a tagged folder never runs, so Bloom would show a working download that does nothing.

## Decision

In `internal/bloom/romdirs.go`:

- A static table maps RomM slugs to Bloom tags, best first (`platformTags`, taken from the 2026-12-06 Bloom preview images). `Automatic` returns the first tag that has a folder on the card; several slugs may resolve to the same folder.
- Folders are found by scanning `ROMS_PATH` for tagged names only, indexed by tag. Folders are never created: if Bloom ships no folder for a system, no platform maps there.
- Player overrides (`PlatformDirs` in `internal/config/config.go`, stored in `$CONFIG_PATH/Grout/config.json`) win over the table: a folder name, or empty for "don't download". `auto` deletes the override; `skip` stores empty.
- Only Bloom's own tagged folders can be chosen as an override (`setMapping` in `cmd/grout-cli/main.go` rejects anything else), because the tag picks the emulator.
- A platform with no folder — Automatic misses and no override — is hidden from browsing and cannot be downloaded to. The mapping screen still lists it, as `no folder` or `folder missing` when a mapped folder was renamed or deleted.

## Consequences

### Positive

- The common case needs no setup: the slug table covers the systems in the preview images, and folder lookup survives the player renaming a folder's display name, since only the tag matters.
- Systems the table misses are recoverable in-app through Folder Mapping, without a config file edit.

### Negative

- The slug→tag table is a snapshot of one Bloom preview; a new system or slug is invisible until someone adds a row (or the player maps it by hand).
- Two RomM platforms can legitimately share a folder, so browse counts and installed markers are per-folder facts, not per-platform guarantees.
