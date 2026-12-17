# Grout for Bloom: browse a RomM server and download games onto the card.
#
# Bloom sources this file after a prelude that defines its UI verbs (list,
# keyboard, confirm, message, image, progress, notify) as shell functions, so this is
# POSIX sh for BusyBox ash. Every screen is drawn here; bin/arm64/grout-cli
# talks to RomM and writes the files.

# The 2026-12-06 preview prelude exports PAK_DIR; bloom-app-syncthing reports
# later builds renamed it APP_DIR. Bloom also cds into the folder first.
APP_DIR="${APP_DIR:-${PAK_DIR:-$(pwd)}}"
GROUT_CLI="${GROUT_CLI:-$APP_DIR/bin/arm64/grout-cli}"

# Scratch files live in RAM: they are rewritten on every screen, and steady
# writes to a FAT card are what corrupt it on an unclean shutdown.
RUN_DIR="${GROUT_RUN_DIR:-/tmp/grout}"
OUT="$RUN_DIR/out"
ERR="$RUN_DIR/err"
RC="$RUN_DIR/rc"
LOG_FILE="${LOGS_PATH:-$RUN_DIR}/Grout.app.log"

PAGE_SIZE=50
EXIT_NEED_LOGIN=3
EXIT_NO_DEVICE_PAIRING=4
EXIT_NEED_PAIRING=5
TAB="$(printf '\t')"
PREV_PAGE="< Previous page"
NEXT_PAGE="Next page >"
ALL_MISSING="Download all missing"
MAP_AUTOMATIC="Automatic"
MAP_SKIP="Don't download"
# X on a game marks it: with x set, Bloom's list prints the action name as a
# second line when X is pressed. Bloom draws no checkmark of its own (a row
# ending in " [x]" only loses that end), so a mark is a prefix on the label.
MARK_ACTION="SELECT"
MARKED="[x] "
# Y downloads the marked games. With one action, Bloom takes it on Y without
# a popup and prints it as the second line, like x.
DOWNLOAD_ACTION="DOWNLOAD"
MISSING_ART="Download missing box art"
CHECK_UPDATE="Check for update"
# How long to wait for RomM to report an approval after the player presses A.
# grout-cli polls every 5 seconds, so two polls fit.
APPROVAL_WAIT="${GROUT_APPROVAL_WAIT:-12}"
# How long the QR stays up before the app checks for an approval and shows
# it again, so an approved handheld moves on without a button press.
QR_SECONDS="${GROUT_QR_SECONDS:-5}"

mkdir -p "$RUN_DIR"

# Bloom reads this script's stdout, so it cannot see the app as finished while
# a child we started still holds it. The pairing poller is the only one that
# can outlive a screen.
PAIR_PID=""
stop_pairing() {
    [ -n "$PAIR_PID" ] && kill "$PAIR_PID" 2>/dev/null
    PAIR_PID=""
}
trap stop_pairing EXIT INT TERM HUP

# Bloom draws a header on one line, and the clock and Wi-Fi icons cover its
# right end: on a 640-pixel screen about 30 characters stay clear. Cut longer
# headers with "...". The cut counts bytes, so a name with accents is cut a
# little early.
HEADER_MAX=28
fit() {
    fit_max="${2:-$HEADER_MAX}"
    if [ "${#1}" -le "$fit_max" ]; then
        printf '%s' "$1"
    else
        printf '%s...' "$(printf '%s' "$1" | cut -c "1-$((fit_max - 3))")"
    fi
}

log() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $*" >>"$LOG_FILE" 2>/dev/null
}

# Not every BusyBox sleep takes a fraction. A whole second per quick call
# would make every screen feel slow, so ask once.
if sleep 0.1 2>/dev/null; then TICK=0.2; else TICK=1; fi

# Run grout-cli behind a progress bar, so a slow server is a moving bar and
# not a frozen screen. Output lands in $OUT, the error sentence in $ERR, and
# the exit code is returned. grout-cli bounds every request, so this ends.
cli() {
    cli_label="$1"
    shift
    rm -f "$RC"
    { "$GROUT_CLI" "$@" >"$OUT" 2>"$ERR"; echo "$?" >"$RC"; } &
    cli_worker=$!
    (
        cli_pct=0
        while [ ! -f "$RC" ]; do
            echo "$cli_pct"
            [ "$cli_pct" -lt 90 ] && cli_pct=$((cli_pct + 5))
            sleep "$TICK"
        done
        echo 100
    ) | progress "$(fit "$cli_label")"
    wait "$cli_worker"
    cli_rc="$(cat "$RC" 2>/dev/null)"
    log "grout-cli $1 exited ${cli_rc:-?}"
    return "${cli_rc:-1}"
}

# Explain the last failure. A rejected sign-in goes straight to signing in
# again, because that is the only thing the player can do about it.
show_error() {
    if [ "$1" = "$EXIT_NEED_LOGIN" ]; then
        message "Your RomM sign-in is no longer valid. Please sign in again." title "Signed Out"
        sign_in
        return
    fi
    if [ "$1" = "$EXIT_NEED_PAIRING" ]; then
        confirm "Save sync needs a new QR sign-in. Sign in now?" title "Sign In Again" action "SIGN IN" cancel "BACK" && sign_in
        return
    fi
    se_text="$(head -n 3 "$ERR" 2>/dev/null)"
    log "error: $se_text"
    message "${se_text:-Something went wrong.}" title "Error"
}

# Show Bloom's list and print the chosen item. Returns 1 when the player backs
# out. Every item grout-cli sends ends in a size or a count, so no game name
# can be read as one of list's own words (title, at, size...).
list_items() {
    li_title="$(fit "$1")"
    li_at="$2"
    shift 2
    printf '%s\n' "$@" >"$RUN_DIR/items"
    [ -n "$li_at" ] && set -- "$@" at "$li_at"
    [ -n "$LIST_X" ] && set -- "$@" x "$LIST_X"
    [ -n "$LIST_Y" ] && set -- "$@" actions "$LIST_Y" hint "$LIST_Y_HINT"
    li_raw="$(list "$@" title "$li_title")" || return 1
    li_out="$(printf '%s\n' "$li_raw" | sed -n 1p)"
    printf '%s\n' "$li_raw" | sed -n 2p >"$RUN_DIR/list_action"
    [ -n "$li_out" ] || return 1
    # Not confirmed on a device: whether list answers with the label or the
    # row number. Take either.
    if ! grep -qxF -- "$li_out" "$RUN_DIR/items"; then
        case "$li_out" in
            *[!0-9]*) ;;
            *) li_out="$(sed -n "$((li_out + 1))p" "$RUN_DIR/items")" ;;
        esac
    fi
    printf '%s\n' "$li_out"
}

# The id on the first "<id>\t<label>" row whose label matches.
id_for() {
    awk -F "$TAB" -v label="$1" '$2 == label { print $1; exit }' "$2"
}

sign_in() {
    if [ -n "$SERVER" ]; then
        SERVER="$(keyboard "RomM server" default "$SERVER")" || return 1
    else
        SERVER="$(keyboard "RomM server (ip:port)")" || return 1
    fi
    [ -n "$SERVER" ] || return 1
    pair_device
    case "$?" in
        0) return 0 ;;
        "$EXIT_NO_DEVICE_PAIRING") sign_in_with_code ;;
        *) return 1 ;;
    esac
}

# grout-cli prints the username as its second line once signed in. The file
# says so even when this shell has not yet reaped the finished poller, which
# kill -0 would still report as alive.
pairing_running() {
    [ "$(wc -l <"$OUT" 2>/dev/null)" -lt 2 ] && kill -0 "$PAIR_PID" 2>/dev/null
}

# Wait, behind a bar, until the pairing poller exits, the file $1 (when
# given) has something in it, or $2 seconds pass.
wait_for_pairing() {
    wp_file="$1"
    wp_limit="$2"
    (
        wp_ticks=0
        while pairing_running; do
            [ -n "$wp_file" ] && [ -s "$wp_file" ] && break
            [ "$wp_ticks" -ge "$wp_limit" ] && break
            echo $((wp_ticks * 90 / wp_limit))
            wp_ticks=$((wp_ticks + 1))
            sleep 1
        done
        echo 100
    ) | progress "$(fit "$3")"
}

# RomM 5.0+ pairing: grout-cli opens the request, draws its approval link as
# a QR code, and polls in the background while the code is on screen. The
# player scans it with a phone, approves in RomM, and presses A.
#
# The QR is shown with "for", so it comes down on its own and the loop sees
# an approval without waiting on a button. With "for", A, B and the timeout
# all return 0, so a picture that ends early means a button was pressed.
pair_device() {
    pd_qr="$RUN_DIR/pair.png"
    rm -f "$pd_qr" "$OUT" "$ERR"
    "$GROUT_CLI" pair "$SERVER" "$pd_qr" >"$OUT" 2>"$ERR" &
    PAIR_PID=$!
    wait_for_pairing "$OUT" 30 "Contacting server..."

    if [ ! -s "$OUT" ]; then
        if kill -0 "$PAIR_PID" 2>/dev/null; then
            stop_pairing
            message "No answer. Check the address and Wi-Fi." title "Sign In Failed"
            return 1
        fi
        wait "$PAIR_PID"
        pd_rc=$?
        PAIR_PID=""
        log "pair exited $pd_rc before showing a code"
        [ "$pd_rc" = "$EXIT_NO_DEVICE_PAIRING" ] && return "$pd_rc"
        se_text="$(head -n 3 "$ERR" 2>/dev/null)"
        message "${se_text:-Could not start pairing.}" title "Sign In Failed"
        return 1
    fi

    pd_code="$(head -n 1 "$OUT" | cut -f1)"
    while pairing_running; do
        pd_shown="$(date +%s)"
        image "$pd_qr" title "Code $pd_code: scan to approve" for "$QR_SECONDS"
        [ $(($(date +%s) - pd_shown)) -ge $((QR_SECONDS - 1)) ] && continue
        wait_for_pairing "" "$APPROVAL_WAIT" "Checking approval..."
        pairing_running || break
        if ! confirm "Not approved in RomM yet. Keep waiting?" title "Sign In" action "WAIT" cancel "STOP"; then
            stop_pairing
            return 1
        fi
    done

    wait "$PAIR_PID"
    pd_rc=$?
    PAIR_PID=""
    log "pair exited $pd_rc"
    if [ "$(wc -l <"$OUT")" -ge 2 ]; then
        notify "Signed in as $(tail -n 1 "$OUT")" for 2
        return 0
    fi
    se_text="$(head -n 3 "$ERR" 2>/dev/null)"
    message "${se_text:-Could not sign in.}" title "Sign In Failed"
    return 1
}

# Servers older than RomM 5.0 cannot pair, so the player types a code made
# in the web UI instead.
sign_in_with_code() {
    si_code="$(keyboard "Pairing code from RomM")" || return 1
    [ -n "$si_code" ] || return 1

    if cli "Signing in..." login "$SERVER" "$si_code"; then
        notify "Signed in as $(cat "$OUT")" for 2
        return 0
    fi
    se_text="$(head -n 3 "$ERR" 2>/dev/null)"
    message "${se_text:-Could not sign in.}" title "Sign In Failed"
    return 1
}

# Run a grout-cli download command under Bloom's bar. grout-cli prints
# percentages as the files arrive, which is exactly what progress reads.
run_download() {
    rd_label="$1"
    shift
    rm -f "$RC"
    { "$GROUT_CLI" "$@" 2>"$ERR"; echo "$?" >"$RC"; } | progress "$(fit "$rd_label")"
    rd_rc="$(cat "$RC" 2>/dev/null)"
    log "grout-cli $* exited ${rd_rc:-?}"
    [ "${rd_rc:-1}" = 0 ] && return 0
    show_error "${rd_rc:-1}"
    return 1
}

download_rom() {
    dr_name="$2"
    if ! confirm "Download $dr_name?" title "Download" action "DOWNLOAD" cancel "BACK"; then
        return 1
    fi
    run_download "Downloading $dr_name" download "$1" || return 1
    notify "Ready: $(fit "$dr_name" 22)" for 2
}

# Fetch every marked game in one run behind one bar. grout-cli keeps the
# games that worked when another fails, so the marks are cleared either way.
download_marked() {
    dm_count="$(wc -l <"$1" | tr -d ' ')"
    confirm "Download $dm_count games?" title "Download" action "DOWNLOAD" cancel "BACK" || return 1
    # shellcheck disable=SC2046 # one word per id is what grout-cli wants
    run_download "Downloading $dm_count games" download $(cut -f1 "$1")
    dm_rc=$?
    : >"$1"
    [ "$dm_rc" = 0 ] && notify "Downloaded $dm_count games" for 2
    return 0
}

# The BIOS files of one platform. Bloom keeps them in bios/ (a few systems
# use a subfolder there), and grout-cli knows which.
bios_files() {
    bf_platform="$1"
    bf_title="$2"
    bf_last=""
    while :; do
        if ! cli "Loading BIOS files..." bios "$bf_platform"; then
            show_error "$cli_rc"
            return
        fi
        cp "$OUT" "$RUN_DIR/bios"
        if [ ! -s "$RUN_DIR/bios" ]; then
            message "RomM has no BIOS files for this system." title "$(fit "$bf_title")"
            return
        fi

        set --
        # A "* " label means the file is already on the card.
        grep -qv "$TAB\\* " "$RUN_DIR/bios" && set -- "$ALL_MISSING"
        while IFS="$TAB" read -r bf_id bf_label; do
            set -- "$@" "$bf_label"
        done <"$RUN_DIR/bios"
        bf_choice="$(list_items "$bf_title" "$bf_last" "$@")" || return
        bf_last="$bf_choice"

        if [ "$bf_choice" = "$ALL_MISSING" ]; then
            if run_download "Downloading BIOS files" bios-download "$bf_platform"; then
                notify "BIOS files downloaded" for 2
                # Nothing is missing now, so the reloaded list drops this row.
                bf_last=""
            fi
            continue
        fi
        bf_id="$(id_for "$bf_choice" "$RUN_DIR/bios")"
        [ -n "$bf_id" ] || continue
        bf_name="${bf_choice% - *}"
        bf_name="${bf_name#\* }"
        confirm "Download $bf_name?" title "BIOS" action "DOWNLOAD" cancel "BACK" || continue
        if run_download "Downloading $bf_name" bios-download "$bf_platform" "$bf_id"; then
            notify "Saved: $(fit "$bf_name" 22)" for 2
            # The reloaded list marks the file, so the cursor follows it.
            case "$bf_last" in "* "*) ;; *) bf_last="* $bf_last" ;; esac
        fi
    done
}

bios_menu() {
    if ! cli "Loading platforms..." platforms --bios; then
        show_error "$cli_rc"
        return
    fi
    cp "$OUT" "$RUN_DIR/bios_platforms"
    if [ ! -s "$RUN_DIR/bios_platforms" ]; then
        message "No BIOS files for systems Bloom plays." title "BIOS Files"
        return
    fi
    bm_last=""
    while :; do
        set --
        while IFS="$TAB" read -r bm_id bm_label; do
            set -- "$@" "$bm_label"
        done <"$RUN_DIR/bios_platforms"
        bm_choice="$(list_items "BIOS Files" "$bm_last" "$@")" || return
        bm_last="$bm_choice"
        bm_id="$(id_for "$bm_choice" "$RUN_DIR/bios_platforms")"
        [ -n "$bm_id" ] && bios_files "$bm_id" "${bm_choice% (*} BIOS"
    done
}

# Where each RomM platform's games go. Most find their Bloom folder by its
# tag; this is for the ones that do not, or that the player wants elsewhere
# or not at all.
folder_mapping() {
    if ! cli "Loading platforms..." mappings; then
        show_error "$cli_rc"
        return
    fi
    cp "$OUT" "$RUN_DIR/mappings"
    if [ ! -s "$RUN_DIR/mappings" ]; then
        message "RomM has no games yet." title "Folder Mapping"
        return
    fi
    fm_last=""
    while :; do
        set --
        while IFS="$TAB" read -r fm_slug fm_label; do
            set -- "$@" "$fm_label"
        done <"$RUN_DIR/mappings"
        fm_choice="$(list_items "Folder Mapping" "$fm_last" "$@")" || return
        fm_slug="$(id_for "$fm_choice" "$RUN_DIR/mappings")"
        [ -n "$fm_slug" ] || continue
        fm_last="$fm_choice"

        "$GROUT_CLI" folders >"$RUN_DIR/folders" 2>"$ERR" || { show_error "$?"; continue; }
        set -- "$MAP_AUTOMATIC" "$MAP_SKIP"
        while IFS= read -r fm_folder; do
            set -- "$@" "$fm_folder"
        done <"$RUN_DIR/folders"
        fm_target="$(list_items "${fm_choice%: *}" "" "$@")" || continue
        case "$fm_target" in
            "$MAP_AUTOMATIC") fm_target=auto ;;
            "$MAP_SKIP") fm_target=skip ;;
        esac
        "$GROUT_CLI" map "$fm_slug" "$fm_target" 2>"$ERR" || { show_error "$?"; continue; }

        # The label carries the new folder, so reload and keep the cursor on
        # the same platform.
        "$GROUT_CLI" mappings >"$RUN_DIR/mappings" 2>"$ERR" || { show_error "$?"; return; }
        fm_last="$(awk -F "$TAB" -v slug="$fm_slug" '$1 == slug { print $2; exit }' "$RUN_DIR/mappings")"
        notify "Saved" for 1
    done
}

# One page of games at a time: RomM pages its results, and a list of
# thousands would take Bloom a long time to draw.
browse_roms() {
    br_title="$1"
    br_flag="$2"
    br_value="$3"
    br_offset=0
    br_last=""
    # Marked games, as "<id>\t<name>". They stay marked across pages.
    br_marked="$RUN_DIR/marked"
    : >"$br_marked"
    while :; do
        if ! cli "Loading games..." roms "$br_flag" "$br_value" --offset "$br_offset" --limit "$PAGE_SIZE"; then
            show_error "$cli_rc"
            return
        fi
        br_total="$(head -n 1 "$OUT")"
        tail -n +2 "$OUT" >"$RUN_DIR/roms"
        if [ ! -s "$RUN_DIR/roms" ]; then
            message "No games found." title "$(fit "$br_title")"
            return
        fi

        set --
        [ "$br_offset" -gt 0 ] && set -- "$PREV_PAGE"
        while IFS="$TAB" read -r br_id br_label; do
            if grep -q "^$br_id$TAB" "$br_marked"; then
                set -- "$@" "$MARKED$br_label"
            else
                set -- "$@" "$br_label"
            fi
        done <"$RUN_DIR/roms"
        [ $((br_offset + PAGE_SIZE)) -lt "$br_total" ] && set -- "$@" "$NEXT_PAGE"

        br_end=$((br_offset + PAGE_SIZE))
        [ "$br_end" -gt "$br_total" ] && br_end="$br_total"
                # The range takes the end of the header, so only the name is cut.
        br_range="$((br_offset + 1))-$br_end/$br_total"
        # Y shows only when there is something to download.
        br_count="$(wc -l <"$br_marked" | tr -d ' ')"
        br_y=""
        [ "$br_count" -gt 0 ] && br_y="$DOWNLOAD_ACTION"
        br_choice="$(LIST_X="$MARK_ACTION" LIST_Y="$br_y" LIST_Y_HINT="DOWNLOAD $br_count" \
            list_items "$(fit "$br_title" $((HEADER_MAX - ${#br_range} - 1))) $br_range" "$br_last" "$@")" || return
        br_action="$(cat "$RUN_DIR/list_action" 2>/dev/null)"

        # Not confirmed on a device: whether Y prints the action name or the
        # hint. Any second line that is not the mark means Y.
        if [ -n "$br_action" ] && [ "$br_action" != "$MARK_ACTION" ]; then
            # Back from the question keeps the cursor; a download relabels rows.
            br_last="$br_choice"
            download_marked "$br_marked" && br_last=""
            continue
        fi

        case "$br_choice" in
            "$PREV_PAGE")
                br_offset=$((br_offset - PAGE_SIZE))
                br_last=""
                continue
                ;;
            "$NEXT_PAGE")
                br_offset=$((br_offset + PAGE_SIZE))
                br_last=""
                continue
                ;;
        esac

        br_choice="${br_choice#"$MARKED"}"
        br_id="$(id_for "$br_choice" "$RUN_DIR/roms")"
        [ -n "$br_id" ] || continue
        if [ "$br_action" = "$MARK_ACTION" ]; then
            # The row's label changes with its mark, so the cursor follows it.
            if grep -q "^$br_id$TAB" "$br_marked"; then
                grep -v "^$br_id$TAB" "$br_marked" >"$br_marked.tmp"
                mv "$br_marked.tmp" "$br_marked"
                br_last="$br_choice"
            else
                printf '%s\t%s\n' "$br_id" "$br_choice" >>"$br_marked"
                br_last="$MARKED$br_choice"
            fi
            continue
        fi
        # The label is "* [TAG] Name - size"; the player only needs the name.
        br_name="${br_choice% - *}"
        br_name="${br_name#\* }"
        br_name="${br_name#\[*\] }"
        br_last="$br_choice"
        # The reloaded page marks the game as on the card, so the cursor
        # follows the new label.
        if download_rom "$br_id" "$br_name"; then
            case "$br_last" in "* "*) ;; *) br_last="* $br_last" ;; esac
        fi
    done
}

browse_platforms() {
    if ! cli "Loading platforms..." platforms; then
        show_error "$cli_rc"
        return
    fi
    cp "$OUT" "$RUN_DIR/platforms"
    if [ ! -s "$RUN_DIR/platforms" ]; then
        message "No games for systems Bloom plays. See Folder Mapping." title "Platforms"
        return
    fi
    bp_last=""
    while :; do
        set --
        while IFS="$TAB" read -r bp_id bp_label; do
            set -- "$@" "$bp_label"
        done <"$RUN_DIR/platforms"
        bp_choice="$(list_items "Platforms" "$bp_last" "$@")" || return
        bp_last="$bp_choice"
        bp_id="$(id_for "$bp_choice" "$RUN_DIR/platforms")"
        [ -n "$bp_id" ] && browse_roms "${bp_choice% (*}" --platform "$bp_id"
    done
}

search_games() {
    if [ -n "$LAST_SEARCH" ]; then
        sg_text="$(keyboard "Search games" default "$LAST_SEARCH")" || return
    else
        sg_text="$(keyboard "Search games")" || return
    fi
    [ -n "$sg_text" ] || return
    LAST_SEARCH="$sg_text"
    browse_roms "\"$sg_text\"" --search "$sg_text"
}

# RomM decides which way each save goes; grout-cli writes what it did to a
# file, because its output is the progress bar.
sync_saves() {
    ss_summary="$RUN_DIR/sync_summary"
    rm -f "$ss_summary"
    run_download "Syncing saves..." sync --summary "$ss_summary" || return
    message "$(cat "$ss_summary" 2>/dev/null)" title "Sync Saves"
}

# Covers for games already on the card, such as ones downloaded before box
# art was turned on. grout-cli writes what it did to a file, because its
# output is the progress bar.
missing_box_art() {
    mb_summary="$RUN_DIR/art_summary"
    rm -f "$mb_summary"
    run_download "Getting box art..." box-art --summary "$mb_summary" || return
    message "$(cat "$mb_summary" 2>/dev/null)" title "Box Art"
}

# The update replaces this folder while app.sh runs. The shell keeps reading
# the old copy, which stays open, but nothing after the swap should rely on
# it, so Grout closes and the player opens the new one.
check_update() {
    cli "Checking for update..." update-check || { show_error "$?"; return; }
    cu_tag="$(head -n 1 "$OUT")"
    if [ -z "$cu_tag" ]; then
        message "Grout $("$GROUT_CLI" version) is up to date." title "Update"
        return
    fi
    confirm "Update Grout to $cu_tag?" title "Update" action "UPDATE" cancel "BACK" || return
    run_download "Updating Grout" update "$APP_DIR" || return
    message "Updated to $cu_tag. Open Grout again to use it." title "Update"
    log "updated to $cu_tag"
    exit 0
}

settings_menu() {
    sm_last=""
    while :; do
        sm_art="$("$GROUT_CLI" setting box-art 2>"$ERR")" || { show_error "$?"; return; }
        if [ "$sm_art" = on ]; then sm_label="Box art: On"; else sm_label="Box art: Off"; fi
        sm_choice="$(list_items "Settings" "$sm_last" "$sm_label" "$MISSING_ART" "$CHECK_UPDATE")" || return
        case "$sm_choice" in
            "Box art: On") sm_new=off ;;
            "Box art: Off") sm_new=on ;;
            "$MISSING_ART")
                sm_last="$sm_choice"
                missing_box_art
                continue
                ;;
            "$CHECK_UPDATE")
                sm_last="$sm_choice"
                check_update
                continue
                ;;
            *) continue ;;
        esac
        "$GROUT_CLI" setting box-art "$sm_new" >/dev/null 2>"$ERR" || { show_error "$?"; continue; }
        # The label carries the value, so the cursor follows the new one.
        if [ "$sm_new" = on ]; then sm_last="Box art: On"; else sm_last="Box art: Off"; fi
    done
}

account() {
    "$GROUT_CLI" status >"$OUT" 2>"$ERR" || { show_error "$?"; return; }
    ac_user="$(cut -f1 "$OUT")"
    SERVER="$(cut -f2 "$OUT")"
    if confirm "Signed in as $ac_user on ${SERVER#*://}" title "Account" action "SIGN OUT" cancel "BACK"; then
        "$GROUT_CLI" logout 2>"$ERR" || { show_error "$?"; return; }
        notify "Signed out" for 2
        sign_in || exit 0
    fi
}

main_menu() {
    mm_last=""
    while :; do
        mm_choice="$(list_items "Grout" "$mm_last" "Browse Platforms" "Search Games" "Sync Saves" "BIOS Files" "Folder Mapping" "Settings" "Account")" || return
        mm_last="$mm_choice"
        case "$mm_choice" in
            "Browse Platforms") browse_platforms ;;
            "Search Games") search_games ;;
            "Sync Saves") sync_saves ;;
            "BIOS Files") bios_menu ;;
            "Folder Mapping") folder_mapping ;;
            "Settings") settings_menu ;;
            "Account") account ;;
        esac
    done
}

# --- Start -----------------------------------------------------------------

log "app.sh started: app=$APP_DIR config=${CONFIG_PATH:-unset} roms=${ROMS_PATH:-unset}"

if [ ! -x "$GROUT_CLI" ]; then
    message "grout-cli is missing. Copy the whole Grout.app folder again." title "Error"
    exit 0
fi

SERVER=""
LAST_SEARCH=""
LIST_X=""
LIST_Y=""
LIST_Y_HINT=""
"$GROUT_CLI" status >"$OUT" 2>"$ERR"
case "$?" in
    0) SERVER="$(cut -f2 "$OUT")" ;;
    "$EXIT_NEED_LOGIN") sign_in || exit 0 ;;
    *) show_error 1; exit 0 ;;
esac

main_menu
log "app.sh exited"
