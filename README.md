# Grout for Bloom

A [RomM](https://romm.app) client for the [Bloom](https://github.com/Bloom-CFW/Bloom-Previews) custom firmware. You pair the handheld with your RomM server by scanning a QR code, browse or search its games, download games and BIOS files into the right Bloom folders on the card, and sync battery saves.

It is a Bloom Script app: `app.sh` draws every screen with Bloom's own verbs, and a small static Go binary, `grout-cli`, talks to RomM and writes the files. It borrows its RomM API shapes from [rommapp/grout](https://github.com/rommapp/grout) (MIT).

## Install

1. Run `make release`, or download `Grout.app.zip` from a release.
2. Copy `Grout.app` to `/mnt/SDCARD/_system/apps/`.
3. Open Grout from Apps and enter your server address (for example `192.168.1.10:8080`).
4. On RomM 5.0 or newer, Grout shows a QR code. Scan it with your phone, approve the handheld in RomM, then press A. Press B to cancel. The code under the QR also works at `<server>/pair/device`.
5. On an older RomM, Grout asks for a pairing code instead. To make one, open **Client API Tokens** in RomM's web UI and create a token with `me.read`, `platforms.read`, `roms.read` and `firmware.read`. Save sync needs a QR pairing, so it does not work with a code.

The sign-in is saved in `$CONFIG_PATH/Grout/config.json`. A downloaded game shows in Bloom's menus the next time the system's list loads. A `*` before a game or a BIOS file means it is already on the card.

**Folder Mapping** shows where each RomM platform's games go. Most platforms find their Bloom folder by its tag, for example `gba` goes to `roms/Game Boy Advance (GBA)`. Pick a platform to send its games to another Bloom system folder, to set it back to **Automatic**, or to choose **Don't download**. A platform with no folder is hidden from browsing until it has one. Only Bloom's own `Name (TAG)` folders are offered, because the tag picks the emulator. Mappings are stored on the card and survive signing in again.

**BIOS Files** lists the systems Bloom plays that have BIOS files in RomM. Inside one, pick a single file to fetch (or replace) it, or pick **Download all missing**. Files go to `bios/`, except Neo Geo CD (`bios/neocd/`), Sharp X68000 (`bios/keropi/`) and PICO-8 (`bios/PICO8/`), as Bloom's `bios/README.txt` asks.

**Sync Saves** sends the battery saves of the games on the card to RomM and fetches saves that are newer on the server, for example from Grout on another handheld. RomM decides which way each save goes. A save changed on both sides is not touched: pick which to keep in RomM, then sync again. Before a download replaces a save, Grout copies the old one to `.backup/` in the same folder. Save states are not synced. If you paired before this version, Grout asks you to pair again, because sync needs more permissions.

## How it works

```
Grout.app/
  app.sh              Bloom sources it; menus, keyboard, QR image, confirm, progress
  desc.txt            one line for the Apps list
  icon.png
  bin/arm64/grout-cli built by `make build`
cmd/grout-cli/        the CLI app.sh calls; prints tab-separated lines
internal/romm/        RomM REST client: heartbeat, device pairing, pair-code exchange,
                      platforms, roms, firmware, content, save sync
internal/bloom/       RomM platform slug -> Bloom "roms/<Name> (<TAG>)" folder, BIOS folder, save folders
internal/install/     download to a hidden .part file, unzip multi-file games, then move into place
internal/config/      saved server and token
test/                 app.sh tests against stubbed Bloom verbs and a fake grout-cli
```

| Command | Output |
|---|---|
| `grout-cli pair <url> <qr.png>` | writes the QR, prints `code<TAB>link`, polls RomM, then prints the username |
| `grout-cli login <url> <code>` | the username |
| `grout-cli status` | `user<TAB>url`, or exit code 3 when signed out |
| `grout-cli platforms [--bios]` | `id<TAB>Name (count)` for platforms Bloom has a folder for |
| `grout-cli roms [--platform ID] [--search TEXT] [--offset N] [--limit N]` | total, then `id<TAB>label` |
| `grout-cli download <id>` | percentages 0 to 100, one per line, piped straight into `progress` |
| `grout-cli mappings` | `key<TAB>Name: where its games go` for every platform with games; the key is RomM's `fs_slug`, or `slug` when it has none |
| `grout-cli folders` | Bloom's system folders, one per line |
| `grout-cli map <slug> <folder>\|auto\|skip` | sets where a platform's games go |
| `grout-cli bios <platform-id>` | `id<TAB>label` per BIOS file |
| `grout-cli bios-download <platform-id> [<bios-id>]` | percentages; without an id, every file not on the card |
| `grout-cli sync [--summary FILE]` | percentages; writes what it did, in sentences, to FILE |

Errors go to stderr as one readable sentence. Exit code 3 means "sign in again", 4 means "this server is older than RomM 5.0, so use `login`", and 5 means "save sync needs a new QR pairing".

`app.sh` runs `pair` as a background job. It shows the QR once the first line appears, and reads the exit code with `wait` when the job ends. The pairing asks for `me.read`, `platforms.read`, `roms.read` and `firmware.read`, plus `assets.read`, `assets.write`, `devices.read` and `devices.write` for save sync. The token response carries RomM's `device_id` for the handheld, which every sync call names.

`sync` lists the games on the card, matches each save in `$SAVES_PATH/<core>/<game>.srm` (or `.sav`) to a game by file name, and posts their md5 hashes to `/api/sync/negotiate` in the `autosave` slot, the slot Grout uses on other handhelds. It then runs the uploads and downloads RomM asks for, confirms each download, and closes the session. A `delete` from RomM is ignored, so a sync never removes a save.

## Development

```
make test     go tests against a stubbed RomM API, then the app.sh tests (BusyBox ash and dash)
make lint     go vet + shellcheck -s sh
make release  dist/Grout.app.zip
make push     adb push to a connected device
```

## Research findings

These findings check the original plan against the sources: the Grout and RomM source at their December 2026 heads, bloom-app-syncthing, and the `Bloom-Preview-2026-12-06` images for the TrimUI Brick and the Retro Pixel Pocket. I unpacked those images and read the Bloom Script verb table and its help strings from `bloom.elf`.

| Claim or open question | Finding |
|---|---|
| Grout's `romm`, `sync`, `bios`, `cache` packages can be reused | **Partly.** Grout is MIT, but its module path is the bare `grout`, so other modules cannot import it. `romm` also imports `grout/settings`, and `cache`, `saves` and `cfw/firmware` pull in the gabagool/SDL UI. This app reimplements the small API surface it needs and keeps Grout's endpoint shapes. |
| Bloom apps are POSIX shell with `form`, `message`, `confirm`, `notify`, `progress`, `popup` | **True, and there are more verbs.** Bloom sources `app.sh` after a prelude that defines `message confirm keyboard list popup grid form slideshow progress notify toast sound refresh slider image panelgamma`. `list` and `form` take up to 256 items. `list` takes `title`, `at`, `size`, `actions`, `art` and `icons`. |
| Install path `/mnt/SDCARD/_system/apps/<Name>.app/` | **True.** Bloom's built-in apps use `launch.sh`. Bloom runs `app.sh` when a folder has one. |
| `$APP_DIR` is exported | **Not in this preview.** The 2026-12-06 prelude exports `PAK_DIR`, and bloom-app-syncthing reports that later builds use `APP_DIR`. `app.sh` accepts both. |
| Does Bloom expose ROM folders and platform mappings? | **Yes.** `bloom.sh` exports `ROMS_PATH=/mnt/SDCARD/roms`, `BIOS_PATH`, `SAVES_PATH` and `CONFIG_PATH`. The folders are `roms/<Name> (<TAG>)`, and the tag picks the emulator. `internal/bloom` maps RomM slugs to the 52 tags in the image. |
| Can an app trigger a library refresh? | **No verb exists for it, and none is needed.** Bloom reads the folder when it opens a system's list. |
| Can lists show images? | **Yes.** `list ... art <folder>` and `icons <folder>`, plus `grid`, `image` and `slideshow`. Bloom also has its own cover scraper (libretro thumbnails), so RomM cover art can wait. |
| Can a QR code stay on screen while the app polls? | **Yes, with plain `image`.** From the code of `bloom.elf`: `image <png>` without `for` returns 0 on A and 1 on B. `image <png> for N` returns 0 on A, on B, and at the timeout, so it cannot be cancelled. `image` scales the picture to fit and draws a `title`. |
| Device pairing (RomM 5.0+) | `POST /api/auth/device/init` (open, rate-limited) returns a `device_code`, a `user_code`, and a relative `verification_path_complete`. `POST /api/auth/device/token` answers 400 with `authorization_pending`, `slow_down`, `access_denied` or `expired_token` until approval. The request lives 10 minutes, with a 5-second poll interval. RomM refuses `users.*` scopes for devices. |
| Can an app launch a game? | **Not from Bloom Script.** No verb exists. Bloom's main loop runs `/tmp/next` after `bloom.elf` exits, but that is an internal path, so this app does not use it. |
| Is ARM64 the same on every device? | **On every image published so far.** Both images checked report `arch=aarch64`, and `grout-cli` is a static `linux/arm64` binary. |
| Tools on the device | The root filesystem has `curl`, `wget`, `unzip`, `setsid` and `timeout`. It has no CA bundle that the app can rely on, so `grout-cli` builds in Go's fallback roots for `https` servers. |
| BIOS | Bloom keeps all BIOS files flat in `bios/` like RetroArch's system folder, with a few subfolders (`neocd/`, `keropi/`, `PICO8/`). RomM lists firmware with `GET /api/firmware?platform_id=` and serves it at `/api/firmware/{id}/content/{name}`. RomM's firmware tree is one flat folder per platform, so the subfolder comes from Bloom's rules, not from RomM. Bloom's MSX `Machines/` and `Databases/` folders cannot come from RomM. |
| Saves | Bloom keeps saves in `$SAVES_PATH/<library>/<game>.srm`: `saves/` for the owner and a folder under the config path for the guest. `<library>` is the libretro core's own `library_name` (such as `gpSP`), not the `.so` name, and `<game>` is the ROM file name without its last extension. Bloom writes `core=library` lines to `config/core_names.txt` once a core has run, and `_system/emus/<TAG>.cfg` names a system's default core. |

## Plan

| Phase | Scope | State |
|---|---|---|
| P0 | Sign in with a pairing code, list playable platforms, browse and search by page, download with progress, unpack multi-file games, mark installed games | **Done** |
| P1 | QR device pairing on RomM 5.0+ (typed code kept for older servers); BIOS download into `bios/` and Bloom's subfolders | **Done** |
| P2 | Folder mapping: send a platform's games to any Bloom system folder, back to Automatic, or nowhere; browse and download honour it | **Done** |
| P3 | Save sync through RomM's `/api/sync/negotiate`: upload, download with backup, conflicts left to RomM | **Done** |
| Optional | Cover art with `list ... art`, if Bloom's own scraper is not enough | Optional |

## Not verified on a device

The tests stub Bloom's verbs, so these items need a check on real hardware:

- `list` output: whether it prints the chosen label or the row number. `app.sh` accepts both.
- `keyboard`: whether it exits non-zero when the player presses B.
- `progress`: that it draws a moving bar while it reads percentages from stdin.
- `image`: the A/B exit codes and the `title` word come from reading the code of `bloom.elf`, not from running it.
- The QR code decodes with `zbarimg`, but no phone has scanned it from a handheld screen yet.
- Save folders: the `<library>` folder name and `core_names.txt` come from reading `bloom.elf`. A save for a game whose core has never run on the card waits until the game is started once.
- Wi-Fi: the app does not check for Wi-Fi itself. A missing connection shows up as "could not reach the server".

## License

[MIT](LICENSE). The RomM API shapes follow [rommapp/grout](https://github.com/rommapp/grout), also MIT. `grout-cli` also compiles in two Go modules under the BSD-3-Clause license: `rsc.io/qr`, and `golang.org/x/crypto/x509roots/fallback`, which embeds Mozilla's list of trusted CA roots.
