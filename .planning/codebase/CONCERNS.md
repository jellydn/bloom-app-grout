# Codebase Concerns

**Analysis Date:** 2026-12-16

## Tech Debt

**Key→tag table is a snapshot of one Bloom preview:**

- Issue: `platformTags` in `internal/bloom/romdirs.go` is hand-maintained from the 2026-12-06 preview images, keyed by RomM `fs_slug` then `slug` (the keys exist because RomM can give two platforms one slug, e.g. FBNeo/MAME both `arcade`). A RomM key missing from the table (or a new Bloom system) makes the platform invisible to browsing until the player rescues it via Folder Mapping.
- Files: `internal/bloom/romdirs.go`
- Impact: Low and recoverable in-app; worst case a platform shows as "no folder" and needs a manual mapping.
- Fix approach: Add rows as Bloom/RomM slugs appear; the mapping screen already covers the gap.

**Stringly-typed shell↔Go protocol:**

- Issue: The TSV/percentage line protocol (ADR-0001) is duplicated in `Grout.app/app.sh` parsing and `cmd/grout-cli` printing. Format changes need both sides and rely on the shell transcript tests to catch drift.
- Files: `cmd/grout-cli/main.go`, `Grout.app/app.sh`
- Impact: Any label-format change (separator, `* ` marker, size suffix) can silently break cursor tracking in `app.sh`.
- Fix approach: Keep changes minimal; extend `test/app.test.sh` cases whenever a format string moves.

**No Wi-Fi check before network calls:**

- Issue: The app never checks connectivity itself; a missing connection surfaces only as "could not reach the server" from the failing call.
- Files: `internal/romm/client.go` (`connectionError`), `Grout.app/app.sh`
- Impact: Acceptable today (documented in README Known limitations) but the error does not tell the player to check Wi-Fi.
- Fix approach: Optional pre-flight heartbeat with a Wi-Fi-specific message in `app.sh` sign-in.

## Known Bugs

**None confirmed.**

- No TODO/FIXME/HACK markers exist in the Go or shell sources (checked 2026-12-16), and the full suite (`make check`) is green.
- The behaviours in README "Known limitations" are unverified on hardware, not known-broken; they are tracked under Fragile Areas below.

## Security Considerations

**RomM token stored plaintext on the SD card:**

- Risk: Anyone with the card (or a card reader) can read `$CONFIG_PATH/Grout/config.json`, including the bearer token with read/write scopes for roms, firmware, and saves (`assets.*`, `devices.*`).
- Files: `internal/config/config.go`, `internal/romm/pairing.go` (`PairingScopes`)
- Current mitigation: Scopes are the minimum the app uses (no `users.*`); the file is written atomically. The trust model is physical possession of your own handheld, which is reasonable for this class of app.
- Recommendations: None required for the threat model; do not widen scopes beyond `PairingScopes` without revisiting this.

**Untrusted server-supplied names and archives:**

- Risk: A compromised or malicious RomM server could send file names or zip entries that escape the target folder.
- Files: `internal/install/install.go` (`FirmwarePath`, `safeJoin`, `extractZip`), `internal/bloom/saves.go` (`SaveDir` separator check)
- Current mitigation: BIOS names containing `/` or `\`, or equal to `.`/`..`, are refused; zip entries are confined to the staging folder; a `core_names.txt` library name containing a separator is rejected as a path.
- Recommendations: Keep new server-derived paths behind the same helpers; never `filepath.Join` a raw server name into a card path.

**Embedded fallback CA roots age independently:**

- Risk: On Bloom there is no usable system bundle, so `https` verification relies on `golang.org/x/crypto/x509roots/fallback` embedded at build time. Roots removed from Mozilla's list later would persist until a new Grout release.
- Files: `cmd/grout-cli/main.go` (blank import), `go.mod`
- Current mitigation: Go consults fallback roots only when the system pool is empty, so a good system bundle always wins; Renovate watches the dependency.
- Recommendations: Keep the `x509roots/fallback` version current via Renovate; LAN `http` servers (the common case) are unaffected.

## Performance Bottlenecks

**Sync lists every game on the card before negotiating:**

- Problem: `gamesOnCard` in `cmd/grout-cli/sync.go` pages through all roms of every mapped platform (500 per page) and `os.Stat`s each in its Bloom folder, then `ScanSaves` walks the whole saves tree.
- Files: `cmd/grout-cli/sync.go`, `internal/bloom/saves.go`
- Cause: Matching saves to RomM games by file-name stem requires knowing which games are on the card.
- Improvement path: None planned; it is a once-per-sync cost behind a progress bar. Very large libraries will feel it mainly as wait time before the negotiate call.

**Per-command rescans:**

- Problem: Every `grout-cli` invocation rescans `ROMS_PATH` and reloads `config.json` (`ScanRomDirs`).
- Files: `cmd/grout-cli/main.go`, `internal/bloom/romdirs.go`
- Cause: The CLI is stateless by design (ADR-0001); `app.sh` may call it many times per session.
- Improvement path: None needed at current scale (tens of folders); do not add caching without revisiting ADR-0001.

## Fragile Areas

**Bloom verb behaviours read from `bloom.elf`, not observed on device:**

- Files: `Grout.app/app.sh` (`list_items`, `pair_device`), `docs/research.md`
- Why fragile: Whether `list` prints the label or the row number, whether `keyboard` exits non-zero on B, whether `progress` animates while reading stdin, and the `image` A/B exit codes all come from reading the preview binary. `app.sh` defensively accepts both `list` answers, and the QR loop uses `image ... for N` timing (A, B, and timeout all return 0) so a short display means a button press.
- Safe modification: Change these paths only with the shell tests green and, ideally, a device check; the assumptions are documented inline at each site.
- Test coverage: Stubbed verbs encode the assumptions, so tests cannot catch a wrong assumption — only hardware can.

**Save folder resolution depends on Bloom's own bookkeeping:**

- Files: `internal/bloom/saves.go` (`SaveDir`, `ScanSaves`), `cmd/grout-cli/sync.go` (`pickGame`, `downloadSave`)
- Why fragile: The `<library>` folder name exists only after Bloom has run the core once and recorded it in `config/core_names.txt`; the default core comes from `_system/emus/<TAG>.cfg`. Guest-profile saves live under a different root that `SAVES_PATH` must point at.
- Safe modification: Never guess a library name; `downloadSave` reports "waiting for a first play" instead, and that behaviour is tested.
- Test coverage: Covered by sync tests in `cmd/grout-cli/main_test.go` with fixture `core_names.txt`/`cfg` files; not covered on real hardware.

**Pairing timing heuristics in `app.sh`:**

- Files: `Grout.app/app.sh` (`pair_device`, `wait_for_pairing`, `QR_SECONDS`, `APPROVAL_WAIT`)
- Why fragile: The QR loop infers button presses from elapsed wall-clock seconds (`date +%s`), and `pairing_running` treats a second output line as completion even if the poller has not been reaped. Clock jumps or a hung poller can confuse the loop, though every path ends in a timeout or an explicit stop.
- Safe modification: Keep the trap-kills-poller invariant (`stop_pairing` on EXIT/INT/TERM/HUP) — a leaked background `pair` would hold Bloom's stdout and freeze the device UI.
- Test coverage: Covered in `test/app.test.sh` (timeout, keep-waiting, decline flows are scripted cases).

## Scaling Limits

**Bloom list/form capacity:**

- Current capacity: Bloom's `list`/`form` accept up to 256 items; the app pages games 50 at a time (`PAGE_SIZE` in `Grout.app/app.sh`), well under the limit.
- Limit: Page titles show `offset+1-end of total`; paging beyond a few thousand results is slow but functional.

**Sync negotiation scope:**

- Current capacity: `MaxSyncRomIDs = 500` rom ids per negotiate call (`internal/romm/sync.go`); saves actually sent widen the server's scope beyond the list.
- Limit: A game beyond the first 500 on-card ids with no local save may not be offered a download until its id falls inside the window. Documented in code, accepted for now.

**Pairing lifetime:**

- Current capacity: Device requests live 10 minutes server-side; `pair` polls until the server-given expiry.
- Limit: Slow approvals expire and must be restarted from the sign-in screen.

## Dependencies at Risk

**`rsc.io/qr`:**

- Risk: Single-author, slow-moving library (v0.2.0). The app uses only `qr.Encode` + `code.Black` and draws modules itself, so the blast radius is tiny.
- Impact: Low. QR payloads are short verification URLs; the format is stable.
- Migration plan: None needed; replacing it would mean reimplementing QR encoding, which is worse.

**`golang.org/x/crypto/x509roots/fallback`:**

- Risk: Pseudo-version pinned in `go.sum`; its currency tracks the Go release cadence, and it must stay compatible with the Go 1.26 toolchain in `go.mod`.
- Impact: `https` RomM servers stop verifying after a root rotation until the app is rebuilt with a newer fallback.
- Migration plan: Renovate (`renovate.json`) proposes updates; CI reads the Go version from `go.mod`, so a toolchain bump is one PR.

## Missing Critical Features

**Cover art:**

- Problem: Lists are text-only. Bloom has `list ... art` and its own libretro-thumbnail scraper, so this is deliberately deferred.
- Blocks: Nothing functional; visual browsing only.

**Launching a game from the app:**

- Problem: Bloom Script exposes no launch verb (the internal `/tmp/next` path is deliberately unused, per `docs/research.md`).
- Blocks: The player returns to Bloom's menus to start a downloaded game. By platform design, not an omission.

**Save-state sync and delete sync:**

- Problem: Only battery saves (`.srm`/`.sav`) sync, and server `delete` operations are intentionally ignored.
- Blocks: Nothing the app promises; both are documented decisions (ADR-0005).

## Test Coverage Gaps

**`internal/romm` and `internal/config` have no direct unit tests:**

- What's not tested: Client internals and config load/save in isolation.
- Files: `internal/romm/`, `internal/config/config.go`
- Risk: Low — both are exercised end-to-end through `cmd/grout-cli/main_test.go` (`stubRomM`), including atomic-save behaviour indirectly.
- Priority: Low

**On-device behaviour (the stubbed-verbs gap):**

- What's not tested: Everything in README "Known limitations" — real `list`/`keyboard`/`progress`/`image` semantics, a phone scanning the handheld screen, real save-folder naming on both preview devices, Wi-Fi absence handling.
- Files: `Grout.app/app.sh`, `test/stubs/`
- Risk: Medium — these are the only behaviours that can still be wrong in a released build, and the stubs encode the assumptions rather than checking them.
- Priority: High (first device session after any `app.sh` UI change)

**BusyBox ash only in CI, dash locally:**

- What's not tested: Locally `test/run.sh` silently skips missing shells, so a developer without BusyBox runs dash only.
- Files: `test/run.sh`
- Risk: Low — CI installs BusyBox and runs both; local green is necessary but not sufficient.
- Priority: Low

---

_Concerns audit: 2026-12-16_
