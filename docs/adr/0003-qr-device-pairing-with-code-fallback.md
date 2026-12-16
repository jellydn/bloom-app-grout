# 3. QR device pairing first, pairing-code fallback for older servers

Date: 2026-12-16

## Status

Accepted

## Context

Signing in on a handheld keyboard is the worst part of the flow. RomM 5.0 added device pairing: the device opens a request with `POST /api/auth/device/init`, shows the approval link as a QR code, and polls `POST /api/auth/device/token` until someone approves it in RomM's web UI. Older servers only support Client API Tokens made in the web UI and exchanged once for an API token (`POST /api/client-tokens/exchange`).

Two security facts shape the design: RomM refuses `users.*` scopes for devices (so `me.read` is how the app learns the username), and a code-made token belongs to no device entry — but save sync must name the handheld's RomM `device_id` on every call.

## Decision

- Pair by QR whenever the server supports it. `Heartbeat` reports the version; `SupportsDevicePairing` treats RomM 5.0+ as pairing-capable and anything unparsable as older. `pair` exits `4` on an older server, and `app.sh` falls back to typing a pairing code.
- Request exactly the scopes the app uses (`PairingScopes` in `internal/romm/pairing.go`): `me.read`, `platforms.read`, `roms.read`, `firmware.read` for browsing and downloads, plus `assets.read`, `assets.write`, `devices.read`, `devices.write` for save sync.
- Keep a stable random `client_device_identifier` in the saved config so re-pairing updates the same RomM device entry instead of adding a new one each time. Store RomM's returned `device_id` with the sign-in.
- A code sign-in clears any stored `device_id`. Save sync without one fails with exit code `5` ("sign in again by QR") instead of syncing anonymously.

Key points:

- `grout-cli pair` runs the whole flow in one process: heartbeat, init, draw the QR as an 8-bit RGBA PNG (Bloom shows `rsc.io/qr`'s 1-bit image as a blank box), print `code<TAB>link`, then poll at the server's interval until its expiry, tolerating Wi-Fi drops (`authorization_pending`, `slow_down` backoff).
- `app.sh` shows the QR in the background while `pair` polls, so approval — not a button press — ends the wait.

## Consequences

### Positive

- Nothing to type on RomM 5.0+ beyond the server address, and the approval is explicit in RomM's web UI.
- Save sync gets a durable device identity, which RomM's sync API requires anyway.

### Negative

- Two sign-in paths to test and explain (`pair` and `login` in `cmd/grout-cli/main.go`), including the exit-4 handoff in `app.sh`.
- Holders of a pre-sync pairing must pair again to gain the sync scopes; the app surfaces this as exit code `5` rather than a partial sync.
