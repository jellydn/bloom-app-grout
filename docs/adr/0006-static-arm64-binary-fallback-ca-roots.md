# 6. Ship one static linux/arm64 binary with embedded fallback CA roots

Date: 2026-12-16

## Status

Accepted

## Context

Every Bloom preview image checked (TrimUI Brick, Retro Pixel Pocket, `Bloom-Preview-2026-12-06`) reports `arch=aarch64`, and the device root filesystem has `curl`, `wget`, `unzip`, `setsid`, and `timeout` — but no CA bundle the app can rely on. Most home RomM servers run plain `http` on a LAN, typed by hand on a handheld keyboard; `https` servers must still work.

The app also writes to a FAT card in a handheld that gets switched off right after a download, sometimes mid-write.

## Decision

- Build one binary: `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath` in the `Makefile` `build` target. Static links nothing from the firmware's libc, so one `Grout.app.zip` works on every image published so far.
- Blank-import `golang.org/x/crypto/x509roots/fallback` in `cmd/grout-cli/main.go`. Go uses its embedded Mozilla roots only when the system has none, which is the Bloom case. The dependency is BSD-3-Clause and is named in the README License section.
- Accept bare `host` or `host:port` input as `http://` (`normalizeServerURL`), because that is what a handheld keyboard produces and how most home servers run.
- Write every file — ROMs, BIOS files, synced saves, and the JSON config — to a hidden temporary name first, `Sync()` it, then rename into place (`internal/install/install.go`, `internal/config/config.go`). For multi-file games RomM sends a zip: unpack to a staging folder, then replace the old copy only once the new one is complete. Zip entries and server-sent file names are confined to their target folders (`safeJoin`, `FirmwarePath`).
- Bound the waits that matter on a handheld: 30s per API request, 10s dial, and a 60s stall timeout for downloads (reset on every byte, so a large ROM has no total deadline).

## Consequences

### Positive

- One release artifact for all current devices, and `https` RomM servers work without a device CA bundle.
- A power cut mid-write leaves the previous file (or a hidden `.part` file Bloom never lists), never a truncated game.

### Negative

- A future non-aarch64 Bloom device needs a second build target and an `app.sh` binary-path change; nothing in the current layout anticipates it.
- Embedded fallback roots age independently of the device OS. Go only consults them when the system pool is empty, so a stale bundle cannot shadow a good system one — but on Bloom there is no update path except a new Grout release.
- The stall timeout cannot tell a dead server from a very slow one; it reports honestly ("the download stopped receiving data") and the player retries.
