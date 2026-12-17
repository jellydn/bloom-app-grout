# Grout for Bloom 👋

<p align="center">
  <img src="Grout.app/icon.png" alt="Grout icon" width="90" height="90" />
</p>

[![GitHub license](https://img.shields.io/github/license/jellydn/bloom-app-grout)](https://github.com/jellydn/bloom-app-grout/blob/main/LICENSE)
[![GitHub stars](https://img.shields.io/github/stars/jellydn/bloom-app-grout)](https://github.com/jellydn/bloom-app-grout/stargazers)

A [RomM](https://romm.app) client for the [Bloom](https://github.com/Bloom-CFW/Bloom-Previews) custom firmware. Pair the handheld with your RomM server by scanning a QR code, browse or search its games, download games and BIOS files into the right Bloom folders on the card, and sync battery saves.

It is a Bloom Script app: `Grout.app/app.sh` draws every screen with Bloom's own verbs, and a small static Go binary, `grout-cli`, talks to RomM and writes the files. It borrows its RomM API shapes from [rommapp/grout](https://github.com/rommapp/grout) (MIT).

## Screenshots

These screens are drawn by Bloom's own `bloom.elf` (TrimUI Brick, 1024×768, default theme) with the labels Grout sends it. They were captured off the device, so the battery icon shows as empty.

| Main menu | QR pairing | Platforms |
| :---: | :---: | :---: |
| <img src="docs/screenshots/bloom-main-menu.png" alt="Grout main menu" width="280" /> | <img src="docs/screenshots/bloom-pairing.png" alt="QR pairing screen with the approval code in the title" width="280" /> | <img src="docs/screenshots/bloom-platforms.png" alt="Platform list with Arcade (FBNeo) and Arcade (MAME)" width="280" /> |
| **Games, two marked with X** | **Downloading** | **Settings** |
| <img src="docs/screenshots/bloom-multi-select.png" alt="Game list with two games marked [x] and a Y DOWNLOAD 2 button hint" width="280" /> | <img src="docs/screenshots/bloom-progress.png" alt="Progress bar while downloading two games" width="280" /> | <img src="docs/screenshots/bloom-settings.png" alt="Settings with Box art, Download missing box art, and Check for update" width="280" /> |

<p align="center">
  <img src="docs/screenshots/grout-cli-platforms.png" alt="grout-cli pairing, status, and platform listing against a local RomM 5.5.2 server" width="800" />
</p>

## Features

- 📱 **QR device pairing** — On RomM 5.0 or newer, scan a QR code with your phone and approve the handheld in RomM. A typed pairing code still works on older servers.
- 🎮 **Browse, search, and download** — List playable platforms, page or search games across platforms, and download with a live progress bar. A `*` marks what is already on the card.
- 🗂️ **Folder Mapping** — Most platforms find their Bloom folder by tag (for example `gba` goes to `roms/Game Boy Advance (GBA)`). Override any platform to another Bloom system folder, back to **Automatic**, or **Don't download**.
- ☑️ **Select several games** — Press X to mark games on any page (they show `[x]`), then press Y to download them all in one run behind one progress bar.
- 🖼️ **Box art** — Optionally save each game's RomM cover where Bloom's game lists show it, and fetch covers for games already on the card.
- 💾 **BIOS download** — Fetch one BIOS file or **Download all missing**, into `bios/` and Bloom's subfolders where a system needs them.
- 🔄 **Save sync** — Send battery saves to RomM and fetch newer ones, for example from Grout on another handheld. RomM decides which way each save goes, and a replaced save is backed up first.
- ⬆️ **Self-update** — **Settings > Check for update** finds the newest Grout release on GitHub and replaces the app on the card.
- ✅ **Safe writes** — Downloads land in a hidden `.part` file and move into place only when complete, so a half-written game never shows up as a broken menu entry.

## Tech Stack

| Technology                                                                        | Purpose                                                                           |
| --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| POSIX sh (BusyBox ash)                                                            | `Grout.app/app.sh` — every screen, drawn with Bloom Script verbs                  |
| Go 1.26                                                                           | `grout-cli` — RomM client and file writes, built as a static `linux/arm64` binary |
| [RomM REST API](https://romm.app)                                                 | Heartbeat, device pairing, platforms, roms, firmware, and save sync               |
| [`rsc.io/qr`](https://pkg.go.dev/rsc.io/qr)                                       | QR code for device pairing approval                                               |
| [`golang.org/x/image`](https://pkg.go.dev/golang.org/x/image)                     | Reads JPEG/WebP covers and shrinks them for the handheld                          |
| [`x509roots/fallback`](https://pkg.go.dev/golang.org/x/crypto/x509roots/fallback) | Built-in CA roots for `https` servers, when the device has none                   |

## Prerequisites

**To use Grout:** a Bloom handheld with a RomM server reachable over Wi-Fi. Nothing else to install.

**To build from source:**

- **Go** 1.26 or newer (see `go.mod`)
- **make**, **zip**, and **shellcheck**
- **BusyBox** (`busybox sh`) and/or **dash** for the shell tests — CI installs both

## Quick Start

### Install on the handheld

1. Run `make release`, or download `Grout.app.zip` from a [release](https://github.com/jellydn/bloom-app-grout/releases).
2. Copy `Grout.app` to `/mnt/SDCARD/_system/apps/`.
3. Open Grout from Apps and enter your server address (for example `192.168.1.10:8080`).
4. On RomM 5.0 or newer, Grout shows a QR code. Scan it with your phone and approve the handheld in RomM. Grout signs in by itself within a few seconds. If you press A or B before you approve, Grout asks whether to keep waiting. The code in the title also works at `<server>/pair/device`.
5. On an older RomM, Grout asks for a pairing code instead. To make one, open **Client API Tokens** in RomM's web UI and create a token with `me.read`, `platforms.read`, `roms.read` and `firmware.read`. Save sync needs a QR pairing, so it does not work with a code.

The sign-in is saved in `$CONFIG_PATH/Grout/config.json`. A downloaded game shows in Bloom's menus the next time the system's list loads. A `*` before a game or a BIOS file means it is already on the card.

In a game list, press **X** to mark games, on any page. A marked game shows `[x]` before its name, and the Y button hint shows **DOWNLOAD N**. Press **Y** to download every marked game in one run, behind one progress bar. If one game fails, the others stay on the card.

**Settings > Box art** saves each game's cover from RomM when it downloads. The cover goes to `<system folder>/images/<game>.png`, where Bloom's game lists look for art, and is shrunk to at most 500 pixels. **Settings > Download missing box art** gets covers for the RomM games already on the card that have none.

**Settings > Check for update** asks GitHub for the newest Grout release, pre-releases included. If it is newer, Grout asks first, downloads `Grout.app.zip`, and swaps it in for the app folder. The old app stays until the new one is unpacked and checked, so a failed download changes nothing. Grout then closes; open it again to use the new version. Settings and sign-in live in `$CONFIG_PATH`, so they stay. This needs Wi-Fi, and works from the first release that has it.

Platform names are kept short so they fit on the screen, for example **SNES** and **Mega Drive**. RomM can give two platforms the same name: FBNeo and MAME sets are both "Arcade", so Grout shows **Arcade (FBNeo)** and **Arcade (MAME)**. A custom name you set in RomM is shown as it is.

**Folder Mapping** shows where each RomM platform's games go. Most platforms find their Bloom folder by its tag, for example `gba` goes to `roms/Game Boy Advance (GBA)`. Pick a platform to send its games to another Bloom system folder, to set it back to **Automatic**, or to choose **Don't download**. A platform with no folder is hidden from browsing until it has one. Only Bloom's own `Name (TAG)` folders are offered, because the tag picks the emulator. Mappings are stored on the card and survive signing in again.

**BIOS Files** lists the systems Bloom plays that have BIOS files in RomM. Inside one, pick a single file to fetch (or replace) it, or pick **Download all missing**. Files go to `bios/`, except Neo Geo CD (`bios/neocd/`), Sharp X68000 (`bios/keropi/`) and PICO-8 (`bios/PICO8/`), as Bloom's `bios/README.txt` asks.

**Sync Saves** sends the battery saves of the games on the card to RomM and fetches saves that are newer on the server, for example from Grout on another handheld. RomM decides which way each save goes. A save changed on both sides is not touched: pick which to keep in RomM, then sync again. Before a download replaces a save, Grout copies the old one to `.backup/` in the same folder. Save states are not synced. If you paired before this version, Grout asks you to pair again, because sync needs more permissions.

### Build from source

```bash
git clone https://github.com/jellydn/bloom-app-grout.git
cd bloom-app-grout
make check    # go vet + shellcheck, then Go and shell tests
make release  # dist/Grout.app.zip
```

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
internal/bloom/       RomM platform (fs_slug, then slug) -> Bloom "roms/<Name> (<TAG>)" folder,
                      BIOS folder, save folders
internal/install/     download to a hidden .part file, unzip multi-file games, then move into place;
                      covers into <system>/images/
internal/picture/     8-bit RGBA PNGs (the form Bloom draws) for the QR and covers
internal/config/      saved server, token, device id, folder mappings, settings
test/                 app.sh tests against stubbed Bloom verbs and a fake grout-cli
```

| Command                                                                   | Output                                                                                                                    |
| ------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `grout-cli pair <url> <qr.png>`                                           | writes the QR, prints `code<TAB>link`, polls RomM, then prints the username                                               |
| `grout-cli login <url> <code>`                                            | the username                                                                                                              |
| `grout-cli status`                                                        | `user<TAB>url`, or exit code 3 when signed out                                                                            |
| `grout-cli platforms [--bios]`                                            | `id<TAB>Name (count)` for platforms Bloom has a folder for                                                                |
| `grout-cli roms [--platform ID] [--search TEXT] [--offset N] [--limit N]` | total, then `id<TAB>label`                                                                                                |
| `grout-cli download <id>...`                                              | percentages 0 to 100 for all the games together, one per line, piped straight into `progress`                             |
| `grout-cli setting box-art [on\|off]`                                     | `on` or `off`; with a value, sets it first                                                                                |
| `grout-cli box-art [--summary FILE]`                                      | percentages; fetches covers for games on the card that have none, writes what it did to FILE                              |
| `grout-cli mappings`                                                      | `key<TAB>Name: where its games go` for every platform with games; the key is RomM's `fs_slug`, or `slug` when it has none |
| `grout-cli folders`                                                       | Bloom's system folders, one per line                                                                                      |
| `grout-cli map <key> <folder>\|auto\|skip`                                | sets where a platform's games go; the key is the one `mappings` printed                                                   |
| `grout-cli bios <platform-id>`                                            | `id<TAB>label` per BIOS file                                                                                              |
| `grout-cli bios-download <platform-id> [<bios-id>]`                       | percentages; without an id, every file not on the card                                                                    |
| `grout-cli sync [--summary FILE]`                                         | percentages; writes what it did, in sentences, to FILE                                                                    |

Errors go to stderr as one readable sentence. Exit code 3 means "sign in again", 4 means "this server is older than RomM 5.0, so use `login`", and 5 means "save sync needs a new QR pairing".

`app.sh` runs `pair` as a background job. It shows the QR once the first line appears, for 5 seconds at a time, so it sees an approval without a button press. It treats the username line that `pair` prints as the sign-in, because the job's state and exit code were not reliable on the device. The pairing asks for `me.read`, `platforms.read`, `roms.read` and `firmware.read`, plus `assets.read`, `assets.write`, `devices.read` and `devices.write` for save sync. The token response carries RomM's `device_id` for the handheld, which every sync call names.

`sync` lists the games on the card, matches each save in `$SAVES_PATH/<core>/<game>.srm` (or `.sav`) to a game by file name, and posts their md5 hashes to `/api/sync/negotiate` in the `autosave` slot, the slot Grout uses on other handhelds. It then runs the uploads and downloads RomM asks for, confirms each download, and closes the session. A `delete` from RomM is ignored, so a sync never removes a save.

`grout-cli mappings` and `folders` against the same server, with a test card holding seven Bloom folders. Platforms with no folder are hidden from browsing until they are mapped (see **Folder Mapping** above):

<p align="center">
  <img src="docs/screenshots/grout-cli-mappings.png" alt="grout-cli mappings and folders output" width="520" />
</p>

Architecture decisions are recorded in [`docs/adr/`](docs/adr/), and the research behind the Bloom and RomM claims above is in [`docs/research.md`](docs/research.md).

## Configuration

Bloom exports the paths below to apps; `grout-cli` falls back to the defaults shown when a variable is unset (`cmd/grout-cli/main.go`, `loadEnv`).

| Variable       | Default              | Purpose                                                              |
| -------------- | -------------------- | -------------------------------------------------------------------- |
| `CONFIG_PATH`  | `/mnt/SDCARD/config` | Sign-in, mappings, settings in `$CONFIG_PATH/Grout/config.json`      |
| `ROMS_PATH`    | `/mnt/SDCARD/roms`   | Bloom system folders (`<Name> (<TAG>)`)                              |
| `BIOS_PATH`    | `/mnt/SDCARD/bios`   | BIOS files, flat or in a system subfolder                            |
| `SAVES_PATH`   | `/mnt/SDCARD/saves`  | Battery saves under `<core>/<game>.srm`                              |
| `SDCARD_PATH`  | `/mnt/SDCARD`        | Card root, for `_system/emus/<TAG>.cfg` and `config/core_names.txt`  |
| `PLATFORM`     | —                    | Short device name (for example `brick`), shown in RomM's device list |
| `GROUT_CONFIG` | —                    | Overrides the config file path (used in tests)                       |

`app.sh` also accepts `APP_DIR` or `PAK_DIR` for its own folder, and keeps scratch files in `/tmp/grout` (`GROUT_RUN_DIR` overrides) so steady writes do not wear the FAT card.

## Development

| Command        | Purpose                                                                             |
| -------------- | ----------------------------------------------------------------------------------- |
| `make test`    | Go tests against a stubbed RomM API, then the `app.sh` tests (BusyBox ash and dash) |
| `make lint`    | `go vet` + `shellcheck -s sh`                                                       |
| `make check`   | `make lint` + `make test`                                                           |
| `make release` | Assemble `dist/Grout.app.zip`                                                       |
| `make push`    | `adb push` to a connected device                                                    |
| `make clean`   | Remove the built binary and `dist/`                                                 |

## Known limitations

- Wi-Fi: the app does not check for Wi-Fi itself. A missing connection shows up as "could not reach the server".
- Save sync waits for a first play: Bloom names a save folder after the core's own library name, which it records only once the core has run. A server save for a game whose core has never run on the card waits until the game is started once.
- Save states are not synced, only battery saves.
- Several Bloom behaviors (list output, `keyboard` on B, `progress`, `image` exit codes, the X and Y buttons, box art for multi-file games, save folder names) come from reading `bloom.elf`, not from running it, and are still being checked on a device.

## Contributing

Contributions, issues, and feature requests are welcome! Feel free to check the [issues page](https://github.com/jellydn/bloom-app-grout/issues).

## Show your support

Give a ⭐️ if this project helped you!

## License

Copyright © 2026 Dung Huynh Duc.<br />
This project is [MIT](https://github.com/jellydn/bloom-app-grout/blob/main/LICENSE) licensed. The RomM API shapes follow [rommapp/grout](https://github.com/rommapp/grout), also MIT. `grout-cli` also compiles in three Go modules under the BSD-3-Clause license: `rsc.io/qr`; `golang.org/x/image`, which reads and resizes covers; and `golang.org/x/crypto/x509roots/fallback`, which embeds Mozilla's list of trusted CA roots.

## Author

👤 **Dung Duc Huynh**

- Website / Blog: [https://blog.productsway.com](https://blog.productsway.com)
- Twitter: [@jellydn](https://twitter.com/jellydn)
- Github: [@jellydn](https://github.com/jellydn)
