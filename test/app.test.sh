#!/bin/sh
# Drive the real app.sh against stubbed Bloom verbs and a fake grout-cli.
#
# Each case names the state of the fake device (files under $FAKE), scripts
# the player's answers in $QUEUE, one per line, and checks the transcript the
# stubs write. An empty answer is B, so a case that runs out of answers backs
# out of every screen and app.sh ends.
SRC="$1"
STUBS="$2"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

export FAKE="$ROOT/fake"
export TRANSCRIPT="$ROOT/transcript"
export QUEUE="$ROOT/queue"
export GROUT_RUN_DIR="$ROOT/run"
export LOGS_PATH="$ROOT/logs"
export APP_DIR="$ROOT/Grout.app"
export GROUT_CLI="$STUBS/grout-cli"
# The fake poller answers within a second, so there is no need for the
# device's longer wait after A.
export GROUT_APPROVAL_WAIT=1
# Long enough to tell a button press (at once) from the timeout in whole
# seconds, short enough to keep the suite quick.
export GROUT_QR_SECONDS=5
export PATH="$STUBS:$PATH"
mkdir -p "$LOGS_PATH"
cp -R "$SRC" "$APP_DIR"
# app.sh refuses to start without its binary; the stub stands in for it.
mkdir -p "$APP_DIR/bin/arm64"
cp "$STUBS/grout-cli" "$APP_DIR/bin/arm64/grout-cli"

fail=0
check() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: expected [$2] got [$3]"; fail=1; fi; }
saw() { grep -qF -- "$1" "$TRANSCRIPT" && echo 1 || echo 0; }

# run_app "<fake state files>" answers...
# Runs under a deadline, so a hang fails the case instead of the whole suite.
run_app() {
    rm -rf "$FAKE"
    mkdir -p "$FAKE"
    for given in $1; do touch "$FAKE/$given"; done
    shift
    : >"$TRANSCRIPT"
    printf '%s\n' "$@" >"$QUEUE"
    ( cd "$APP_DIR" && ${TEST_SH:-sh} ./app.sh >/dev/null 2>&1 ) &
    ra_pid=$!
    n=0
    while kill -0 "$ra_pid" 2>/dev/null; do
        n=$((n + 1))
        if [ "$n" -gt 300 ]; then
            kill -9 "$ra_pid" 2>/dev/null
            echo "FAIL app.sh did not finish"
            fail=1
            return
        fi
        sleep 0.1
    done
}

# --- First run: pair by QR, browse a platform, download a game ------------
run_app "" "romm.local:8080" APPROVE \
    "Browse Platforms" "Game Boy Advance (2)" "[GBA] Golden Sun - 8.0 MB" YES
check "asks for a server first" 1 "$(saw 'KEYBOARD: RomM server (ip:port)')"
check "starts pairing with what was typed" 1 "$(saw 'CLI: pair romm.local:8080')"
check "shows the QR grout-cli drew, with the code" 1 "$(saw 'title Code K7QX2M9P: scan to approve for 5')"
check "the QR file exists when shown" 0 "$(saw 'IMAGE MISSING')"
check "never asks for a typed code" 0 "$(saw 'Pairing code')"
check "says who signed in" 1 "$(saw 'NOTIFY: Signed in as dung')"
check "opens the chosen platform by id" 1 "$(saw 'CLI: roms --platform 10 --offset 0 --limit 50')"
check "shows the page range in the title" 1 "$(saw 'Game Boy Advance 1-50/120')"
check "offers the next page" 1 "$(saw '| Next page >')"
check "asks before downloading, by name" 1 "$(saw 'CONFIRM: Download Golden Sun?')"
check "downloads the chosen id" 1 "$(saw 'CLI: download 2')"
check "feeds download percentages to progress" 1 "$(saw 'PROGRESS: Downloading Golden Sun (ended at 100)')"
check "reports the game ready" 1 "$(saw 'NOTIFY: Ready: Golden Sun')"
# After the download the page reloads with the cursor on the game, now marked.
check "keeps the cursor on the downloaded game" 1 "$(saw '| * [GBA] Golden Sun - 8.0 MB')"

# --- Approval with no button press moves on by itself ----------------------
run_app "" "romm.local" WAIT APPROVE
check "shows the QR again after a timeout" 2 "$(grep -c '^IMAGE:' "$TRANSCRIPT")"
check "signs in without a button press" 1 "$(saw 'NOTIFY: Signed in as dung')"
check "does not ask to keep waiting after a timeout" 0 "$(saw 'Keep waiting')"

# --- A button before approval asks; WAIT shows the QR again, STOP cancels ---
run_app "" "romm.local" A YES B ""
check "a button before approval asks to keep waiting" 2 "$(grep -c '^CONFIRM: Not approved in RomM yet' "$TRANSCRIPT")"
check "keeps waiting shows the QR again" 2 "$(grep -c '^IMAGE:' "$TRANSCRIPT")"
check "stopping does not sign in" 0 "$(saw 'NOTIFY: Signed in')"

# --- A declined pairing says so ----------------------------------------------
run_app "declined" "romm.local" A
check "explains a declined pairing" 1 "$(saw 'MESSAGE: the pairing was declined in RomM')"
check "a declined pairing does not reach the menu" 0 "$(saw '| Browse Platforms')"

# --- A server older than 5.0 falls back to a typed code ----------------------
run_app "old-server" "romm.local" "ABCD-1234" "Search Games" "golden sun" "Next page >"
check "asks for a pairing code on an old server" 1 "$(saw 'KEYBOARD: Pairing code')"
check "does not show a QR it cannot use" 0 "$(saw 'IMAGE:')"
check "logs in with the code" 1 "$(saw 'CLI: login romm.local ABCD-1234')"
check "searches across platforms" 1 "$(saw 'CLI: roms --search golden sun --offset 0 --limit 50')"
check "loads the next page" 1 "$(saw 'CLI: roms --search golden sun --offset 50 --limit 50')"
check "offers the previous page there" 1 "$(saw '| < Previous page')"

run_app "old-server" "romm.local" "WRONG"
check "explains a wrong code" 1 "$(saw 'MESSAGE: the pairing code is wrong or has expired')"

# --- BIOS files ----------------------------------------------------------------
run_app "signed-in" "BIOS Files" "Neo Geo CD (2 files)" "Download all missing"
check "lists platforms that have BIOS files" 1 "$(saw 'CLI: platforms --bios')"
check "lists the platform's files" 1 "$(saw 'CLI: bios 14')"
check "offers to fetch what is missing" 1 "$(saw '| Download all missing')"
check "fetches every missing file" 1 "$(saw 'CLI: bios-download 14')"
check "reports the files ready" 1 "$(saw 'NOTIFY: BIOS files downloaded')"
# Once nothing is missing, the list drops the bulk action.
check "drops the bulk action when all are on the card" 1 "$(grep -c '| Download all missing' "$TRANSCRIPT")"

run_app "signed-in" "BIOS Files" "Neo Geo CD (2 files)" "* neocd_f.rom - 128 KB" YES
check "asks before replacing one file, by name" 1 "$(saw 'CONFIRM: Download neocd_f.rom?')"
check "fetches the one file by id" 1 "$(saw 'CLI: bios-download 14 41')"

# --- Folder mapping ------------------------------------------------------------
run_app "signed-in" "Folder Mapping" "Nintendo 64: no folder" "PlayStation (PSX)" \
    "Nintendo 64: PSX (mapped)" "Don't download" \
    "Game Boy Advance: GBA" "Automatic"
check "lists where every platform's games go" 1 "$(saw 'CLI: mappings')"
check "offers automatic, skip and each Bloom folder" 1 "$(saw '| Don'"'"'t download')"
check "titles the folder choice with the platform" 1 "$(saw '| Nintendo 64')"
check "maps the platform to the chosen folder" 1 "$(saw 'CLI: map n64 PlayStation (PSX)')"
check "keeps the cursor on the platform after it changes" 1 "$(saw '| Nintendo 64: PSX (mapped)')"
check "maps Don't download to skip" 1 "$(saw 'CLI: map n64 skip')"
check "maps Automatic to auto" 1 "$(saw 'CLI: map gba auto')"
check "confirms each change" 3 "$(grep -c '^NOTIFY: Saved' "$TRANSCRIPT")"

# --- A failed download explains itself ---------------------------------------
run_app "signed-in download-fails" "Search Games" "x" "* [GBA] Pokemon Emerald - 16.0 MB" YES
check "skips sign-in when already signed in" 0 "$(saw 'CLI: pair')"
check "strips the marks from the name" 1 "$(saw 'CONFIRM: Download Pokemon Emerald?')"
check "shows the download error" 1 "$(saw 'MESSAGE: could not reach the server')"
check "does not claim success" 0 "$(saw 'NOTIFY: Ready:')"
check "hides Y with nothing marked" 0 "$(saw '  | actions')"

# --- X marks games across pages; one run downloads them all ----------------
run_app "signed-in" "Browse Platforms" "Game Boy Advance (2)" \
    "X:[GBA] Golden Sun - 8.0 MB" "Next page >" "X:* [GBA] Pokemon Emerald - 16.0 MB" \
    "X:[x] [GBA] Golden Sun - 8.0 MB" "X:[GBA] Golden Sun - 8.0 MB" \
    "Y:[x] [GBA] Golden Sun - 8.0 MB" YES
check "lists games with X to select" 1 "$(saw '  | SELECT')"
check "shows a marked game with a prefix" 1 "$(saw '  | [x] [GBA] Golden Sun - 8.0 MB')"
check "keeps the cursor on the marked row" 1 "$(grep -A1 -xF '  | at' "$TRANSCRIPT" | grep -cxF '  | [x] [GBA] Golden Sun - 8.0 MB' | grep -qv '^0$' && echo 1 || echo 0)"
check "keeps marks across pages" 1 "$(saw '  | DOWNLOAD 2')"
check "asks once for all of them" 1 "$(saw 'CONFIRM: Download 2 games?')"
check "downloads them in one run, in the order marked" 1 "$(saw 'CLI: download 1 2')"
check "shows one bar for the batch" 1 "$(saw 'PROGRESS: Downloading 2 games (ended at 100)')"
check "never downloads a single game on X" 0 "$(saw 'CONFIRM: Download Golden Sun?')"
check "clears the marks after" 0 "$(sed -n '/CLI: download 1 2/,$p' "$TRANSCRIPT" | grep -c '  | \[x\] ')"

# --- Settings turns box art on and shows the new value ------------------------
run_app "signed-in" "Settings" "Box art: Off"
check "starts with box art off" 1 "$(saw '  | Box art: Off')"
check "turns box art on" 1 "$(saw 'CLI: setting box-art on')"
check "shows it on, with the cursor there" 2 "$(grep -c '  | Box art: On' "$TRANSCRIPT")"

# --- Settings fetches box art for games already on the card ----------------
run_app "signed-in" "Settings" "Download missing box art"
check "fetches missing box art with a summary" 1 "$(saw 'CLI: box-art --summary')"
check "shows a bar while covers arrive" 1 "$(saw 'PROGRESS: Getting box art... (ended at 100)')"
check "says how many covers it saved" 1 "$(saw 'MESSAGE: Covers saved: 3.')"

# --- Settings finds a newer release and updates the app in place ----------
run_app "signed-in update-available" "Settings" "Check for update" YES
check "checks GitHub for a release" 1 "$(saw 'CLI: update-check')"
check "asks before updating, with the tag" 1 "$(saw 'CONFIRM: Update Grout to v0.4.0?')"
check "replaces its own folder" 1 "$(saw "CLI: update $APP_DIR")"
check "shows a bar while it downloads" 1 "$(saw 'PROGRESS: Updating Grout (ended at 100)')"
check "asks the player to open it again" 1 "$(saw 'MESSAGE: Updated to v0.4.0. Open Grout again to use it.')"
check "closes after the update" 0 "$(sed -n '/MESSAGE: Updated/,$p' "$TRANSCRIPT" | grep -c -- '--- list ---')"

run_app "signed-in" "Settings" "Check for update"
check "says when it is up to date" 1 "$(saw 'MESSAGE: Grout v0.3.2 is up to date.')"
check "does not update then" 0 "$(saw 'CLI: update /')"

# --- A long header is cut so the clock and Wi-Fi icons do not cover it ----
run_app "signed-in" "Search Games" "the legend of zelda a link"
check "cuts the name and keeps the page range" 1 "$(saw '  | "the legend of z... 1-50/120')"

# --- A revoked sign-in leads back to signing in ------------------------------
run_app "signed-in revoked" "Browse Platforms"
check "says the sign-in is no longer valid" 1 "$(saw 'MESSAGE: Your RomM sign-in is no longer valid')"
check "offers the saved server again" 1 "$(saw 'KEYBOARD: RomM server default http://romm.local')"

# --- Sync Saves shows what moved; an old sign-in leads to pairing again -----
run_app "signed-in" "Sync Saves"
check "syncs with a summary file" 1 "$(saw 'CLI: sync --summary')"
check "shows the progress of the sync" 1 "$(saw 'PROGRESS: Syncing saves... (ended at 100)')"
check "shows what the sync did" 1 "$(saw 'MESSAGE: Sent 2, received 1.')"

run_app "signed-in needs-pairing" "Sync Saves" YES
check "asks to sign in again for sync" 1 "$(saw 'CONFIRM: Save sync needs a new QR sign-in')"
check "goes on to sign in again" 1 "$(saw 'KEYBOARD: RomM server default http://romm.local')"

exit "$fail"
