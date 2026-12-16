# Technology Stack

**Analysis Date:** 2026-12-16

## Languages

**Primary:**

- Go 1.26.0 (`go.mod` line 3) — all logic: RomM client, pairing, downloads, save sync, in `cmd/grout-cli/` and `internal/`
- POSIX sh for BusyBox ash — the Bloom Script UI in `Grout.app/app.sh` (522 lines), sourced by Bloom on-device

**Secondary:**

- Make (`Makefile`) — build, test, lint, release, and device push targets
- GitHub Actions YAML (`.github/workflows/ci.yml`) — CI check and tag-triggered release

## Runtime

**Environment:**

- Development: any machine with Go >= 1.26, `shellcheck`, `dash` and/or `busybox sh`, `zip` (CI installs them on `ubuntu-latest`)
- Production (device): Bloom custom firmware on `linux/arm64` handhelds; `grout-cli` is a static binary needing no device libc

**Package Manager:**

- Go modules — `go.mod` + `go.sum` (lockfile present, 2 direct dependencies)
- Renovate watches updates: `renovate.json` extends `config:recommended`

## Frameworks

**Core:**

- Bloom Script prelude — Bloom defines the UI verbs (`list`, `keyboard`, `image`, `progress`, `confirm`, `message`, `notify`, …) as shell functions before sourcing `Grout.app/app.sh`; not a dependency, an on-device host API
- Go standard library — `net/http` RomM client (`internal/romm/client.go`), `archive/zip`, `image/png` QR rendering (`cmd/grout-cli/main.go` `writeQR`)

**Testing:**

- Go `testing` + `net/http/httptest` stub RomM server (`cmd/grout-cli/main_test.go`)
- Custom POSIX sh harness (`test/run.sh` → `test/app.test.sh`) driving the real `app.sh` under BusyBox ash and dash

**Build/Dev:**

- GNU Make (`Makefile`) — `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w'`
- `go vet` + ShellCheck (`shellcheck -s sh`) as the lint gate

## Key Dependencies

**Critical:**

- `rsc.io/qr v0.2.0` — QR module matrix for the pairing approval code; rendering is hand-drawn as 8-bit RGBA because Bloom shows the library's own 1-bit PNG as a blank box
- `golang.org/x/crypto/x509roots/fallback` — embedded Mozilla CA roots, used only when the device has no system bundle (Bloom's rootfs cannot be trusted to carry one)

**Infrastructure:**

- None beyond the Go toolchain. No database, no server of its own: all state lives in the RomM server and in files on the SD card.

## Configuration

**Environment:**

- Bloom-exported paths read in `loadEnv` (`cmd/grout-cli/main.go`): `CONFIG_PATH`, `ROMS_PATH`, `BIOS_PATH`, `SAVES_PATH`, `SDCARD_PATH`, `PLATFORM`, plus the test override `GROUT_CONFIG`. All have the `/mnt/SDCARD/...` defaults Bloom uses.
- `app.sh` reads `APP_DIR`/`PAK_DIR`, `GROUT_CLI`, `GROUT_RUN_DIR`, `LOGS_PATH`, `GROUT_APPROVAL_WAIT`, `GROUT_QR_SECONDS`
- Persistent settings: `$CONFIG_PATH/Grout/config.json` (`internal/config/config.go`) — server URL, token, username, device ids, platform folder mappings

**Build:**

- `Makefile` — `ARCH=arm64`, `PUSH_APPS_DIR` (overridable), `APP_NAME=Grout`
- `.github/workflows/ci.yml` — Go version read from `go.mod` via `setup-go@v7`

## Platform Requirements

**Development:**

- Go 1.26+, make, zip, shellcheck, dash and/or busybox for the shell tests

**Production:**

- A Bloom handheld (every published preview image so far is `aarch64`) and a RomM server reachable over Wi-Fi; RomM 5.0+ for QR pairing and save sync

---

_Stack analysis: 2026-12-16_
