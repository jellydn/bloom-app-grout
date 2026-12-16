# External Integrations

**Analysis Date:** 2026-12-16

## APIs & External Services

**RomM REST API (the only external service):**

- RomM server (self-hosted by the player) — heartbeat, sign-in, platforms, roms, firmware/BIOS, content downloads, save sync
- SDK/Client: hand-written client in `internal/romm/client.go`, `internal/romm/pairing.go`, `internal/romm/sync.go` (shapes follow `rommapp/grout`, MIT; see `docs/adr/0002-implement-romm-client-in-house.md`)
- Auth: `Authorization: Bearer <token>` on every authenticated call; `User-Agent: grout-for-bloom`
- Endpoints used: `GET /api/heartbeat`, `GET /api/users/me`, `GET /api/platforms`, `GET /api/roms`, `GET /api/roms/{id}`, `GET /api/roms/{id}/content/{name}`, `GET /api/firmware`, `GET /api/firmware/{id}/content/{name}`, `POST /api/client-tokens/exchange`, `POST /api/auth/device/init`, `POST /api/auth/device/token`, `POST /api/sync/negotiate`, `POST /api/saves`, `GET /api/saves/{id}/content`, `POST /api/saves/{id}/downloaded`, `POST /api/sync/sessions/{id}/complete`, `POST /api/saves` (multipart upload)

**Device pairing (RomM 5.0+):**

- Flow in `internal/romm/pairing.go` + `pair` in `cmd/grout-cli/main.go`: init returns `device_code`, `user_code`, relative `verification_path_complete`; the QR carries `<server><verification_path_complete>`; polling handles `authorization_pending`, `slow_down`, `access_denied`, `expired_token`
- Fallback for older servers: a Client API Token created in RomM's web UI, exchanged once via `ExchangePairCode`

## Data Storage

**Databases:**

- None. RomM owns the library server-side; the handheld keeps only files.

**File Storage:**

- Local SD card only, paths from Bloom-exported env vars with `/mnt/SDCARD` defaults (`cmd/grout-cli/main.go` `loadEnv`)
- Games: `<roms>/<Name> (<TAG>)/` (`internal/bloom/romdirs.go`); BIOS: `<bios>/` plus `neocd/`, `keropi/`, `PICO8/` subfolders (`internal/bloom/bios.go`); saves: `<saves>/<library>/<game>.srm|.sav` (`internal/bloom/saves.go`); settings: `$CONFIG_PATH/Grout/config.json`
- Scratch: `/tmp/grout` on-device (`GROUT_RUN_DIR`), deliberately RAM so steady writes do not wear the FAT card

**Caching:**

- None in the app. Each `grout-cli` invocation is a fresh process that rescans folders and re-reads `config.json`.

## Authentication & Identity

**Auth Provider:**

- RomM itself (self-hosted). Two sign-in routes in `cmd/grout-cli/main.go`: QR device pairing (`pair`, needs RomM 5.0+, yields a token bound to RomM's `device_id` for this handheld) and pair-code exchange (`login`, any version, token bound to no device)
- Scopes requested at pairing (`PairingScopes` in `internal/romm/pairing.go`): `me.read`, `platforms.read`, `roms.read`, `firmware.read`, `assets.read`, `assets.write`, `devices.read`, `devices.write`. RomM refuses `users.*` scopes for devices.
- Save sync requires the QR route: without a stored `device_id`, `sync` exits 5 (`cmd/grout-cli/sync.go`)

## Monitoring & Observability

**Error Tracking:**

- None. No telemetry leaves the handheld.

**Logs:**

- `app.sh` `log()` appends timestamped lines (`grout-cli <cmd> exited <rc>`, errors) to `$LOGS_PATH/Grout.app.log` (default `/tmp/grout/Grout.app.log`)
- `grout-cli` itself prints one readable sentence to stderr per failure; no log framework

## CI/CD & Deployment

**Hosting:**

- GitHub repo `jellydn/bloom-app-grout`; the app runs on the handheld, shipped as `Grout.app.zip`

**CI Pipeline:**

- `.github/workflows/ci.yml` — `check` job on push/PR (setup-go from `go.mod`, install busybox/dash/shellcheck/zip, `make check`); `release` job on `v*` tags (needs `check`, `make release`, publishes `dist/Grout.app.zip` via `gh release create`; `v0.*` and prerelease-suffixed tags become GitHub pre-releases)

## Environment Configuration

**Required env vars:**

- On device (all optional due to defaults): `CONFIG_PATH`, `ROMS_PATH`, `BIOS_PATH`, `SAVES_PATH`, `SDCARD_PATH`, `PLATFORM`
- In `app.sh`: `APP_DIR` or `PAK_DIR` (app folder), `GROUT_CLI`, `GROUT_RUN_DIR`, `LOGS_PATH`
- No `.env` files anywhere in the repo

**Secrets location:**

- The RomM API token lives plaintext in `$CONFIG_PATH/Grout/config.json` on the SD card (`internal/config/config.go`), written atomically via a `.tmp` file + rename. It is the player's own device-local credential; see CONCERNS.md.

## Webhooks & Callbacks

**Incoming:**

- None. The device only makes outbound requests.

**Outgoing:**

- None to third parties. The only outbound HTTP is to the player's RomM server.

---

_Integration audit: 2026-12-16_
