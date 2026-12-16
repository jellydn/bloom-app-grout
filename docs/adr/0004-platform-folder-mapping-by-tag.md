# 4. Map RomM platforms to Bloom folders by tag, with stored overrides

Date: 2026-12-16

## Status

Accepted

## Context

Bloom ships one ROM folder per system it can run, named `<Name> (<TAG>)` such as `roms/Game Boy Advance (GBA)`. The tag in brackets picks the emulator; the name is only for people and may be renamed. RomM platforms carry slugs (`gba`, `genesis`) that do not match Bloom folder names, several RomM platforms share one Bloom core (Famicom Disk System on the Famicom core), and some systems exist under regional twin tags (`GEN` and `MD`). RomM can also give two platforms the same slug and name — FBNeo and MAME sets are both `arcade` on RomM 5.5 — so a slug alone does not always identify a platform; RomM's `fs_slug` (the folder it keeps that platform's games in) does.

A download therefore needs a folder decision per platform. Choosing wrong is worse than choosing nothing: a game outside a tagged folder never runs, so Bloom would show a working download that does nothing.

## Decision

In `internal/bloom/romdirs.go`:

- A static table maps RomM platform keys to Bloom tags, best first (`platformTags`, taken from the 2026-12-06 Bloom preview images). A platform is looked up by its keys, most specific first: `fs_slug`, then `slug` (`Platform.Keys()` in `internal/romm/client.go`; `RomDirs.For`/`Automatic`/`Mapped` take the key list variadically). `Automatic` returns the first tag with a folder on the card for the first key the table knows — even when none of that key's folders exist, it does not fall through to the next key; several platforms may resolve to the same folder.
- Folders are found by scanning `ROMS_PATH` for tagged names only, indexed by tag. Folders are never created: if Bloom ships no folder for a system, no platform maps there.
- Player overrides (`PlatformDirs` in `internal/config/config.go`, stored in `$CONFIG_PATH/Grout/config.json`) win over the table and are keyed by the platform key `mappings` prints (the `fs_slug`, or `slug` when there is none): a folder name, or empty for "don't download". `auto` deletes the override; `skip` stores empty. Mappings saved by slug before `fs_slug` keys were used are still found, because `Mapped` tries each key in order.
- Only Bloom's own tagged folders can be chosen as an override (`setMapping` in `cmd/grout-cli/main.go` rejects anything else), because the tag picks the emulator.
- A platform with no folder — Automatic misses and no override — is hidden from browsing and cannot be downloaded to. The mapping screen still lists it, as `no folder` or `folder missing` when a mapped folder was renamed or deleted.

## Consequences

### Positive

- The common case needs no setup: the slug table covers the systems in the preview images, and folder lookup survives the player renaming a folder's display name, since only the tag matters.
- Systems the table misses are recoverable in-app through Folder Mapping, without a config file edit.

### Negative

- The key→tag table is a snapshot of one Bloom preview; a new system or key is invisible until someone adds a row (or the player maps it by hand).
- Two RomM platforms can legitimately share a folder, so browse counts and installed markers are per-folder facts, not per-platform guarantees.
