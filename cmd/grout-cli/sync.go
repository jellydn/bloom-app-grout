package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jellydn/bloom-app-grout/internal/bloom"
	"github.com/jellydn/bloom-app-grout/internal/config"
	"github.com/jellydn/bloom-app-grout/internal/install"
	"github.com/jellydn/bloom-app-grout/internal/romm"
)

// romPageSize is how many games one list call asks for while finding the
// games on the card. RomM allows up to 1,000.
const romPageSize = 500

// cardGame is a RomM game that is on the card.
type cardGame struct {
	rom romm.Rom
	dir string
	// stem is the name Bloom gives the game's save: its file name without the
	// last extension, or the folder name of a multi-file game.
	stem string
}

// cardSave is a battery save matched to the game it belongs to.
type cardSave struct {
	romm.LocalSave
	path string
}

// syncReport counts what a sync did, for the summary the player reads.
type syncReport struct {
	uploaded, downloaded, conflicts, needPlay, failed int
	firstError                                        error
}

// syncSaves sends the card's battery saves to RomM and fetches newer ones.
// RomM decides each save's direction. A save changed on both sides is never
// overwritten here: the player picks the winner in RomM's web UI.
func syncSaves(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	summaryPath := flags.String("summary", "", "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	// RomM records which saves each device holds, so sync must name this
	// handheld. Only a QR pairing gives it a device entry.
	if cfg.DeviceID == "" {
		return errNeedPairing
	}

	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}
	games, err := gamesOnCard(ctx, client, dirs)
	if err != nil {
		return err
	}
	found, err := bloom.ScanSaves(e.savesPath)
	if err != nil {
		return fmt.Errorf("could not read the saves folder: %w", err)
	}
	saves, err := matchSaves(e, found, games)
	if err != nil {
		return err
	}

	localSaves := make([]romm.LocalSave, 0, len(saves))
	for _, save := range saves {
		localSaves = append(localSaves, save.LocalSave)
	}
	// The server also widens the scope with every game a save was sent for,
	// so a cap on the list never hides a save.
	romIDs := make([]int, 0, len(games))
	for id := range games {
		if len(romIDs) == romm.MaxSyncRomIDs {
			break
		}
		romIDs = append(romIDs, id)
	}
	plan, err := client.NegotiateSync(ctx, cfg.DeviceID, localSaves, romIDs)
	if romm.IsForbidden(err) {
		return errNeedPairing
	}
	if err != nil {
		return err
	}

	var report syncReport
	printPercent := newPercentPrinter(out)
	for i, op := range plan.Operations {
		var opErr error
		switch op.Action {
		case "upload":
			save, ok := saves[op.RomID]
			if !ok {
				continue
			}
			opErr = client.UploadSave(ctx, save.LocalSave, save.path, cfg.DeviceID, plan.SessionID)
			switch {
			case romm.IsConflict(opErr):
				// RomM got a newer save from another device since this
				// negotiation; the next sync reports it as a conflict.
				report.conflicts++
				opErr = nil
			case opErr == nil:
				report.uploaded++
			}
		case "download":
			var wrote bool
			wrote, opErr = downloadSave(ctx, client, e, cfg, op, plan.SessionID, saves, games)
			switch {
			case opErr == nil && wrote:
				report.downloaded++
			case opErr == nil:
				report.needPlay++
			}
		case "conflict":
			report.conflicts++
		}
		// "delete" is left alone on purpose: a battery save holds hours of
		// play, and removing it is the player's call, not a sync's.
		if opErr != nil {
			report.failed++
			if report.firstError == nil {
				report.firstError = opErr
			}
		}
		printPercent(int64(i+1), int64(len(plan.Operations)))
	}

	completed := report.uploaded + report.downloaded
	if err := client.CompleteSync(ctx, plan.SessionID, completed, report.failed); err != nil {
		return err
	}
	fmt.Fprintln(out, 100)
	if *summaryPath != "" {
		return os.WriteFile(*summaryPath, []byte(report.summary()), 0o644)
	}
	return nil
}

func (r syncReport) summary() string {
	var lines []string
	if r.uploaded > 0 || r.downloaded > 0 {
		lines = append(lines, fmt.Sprintf("Sent %d, received %d.", r.uploaded, r.downloaded))
	}
	if r.conflicts > 0 {
		lines = append(lines, fmt.Sprintf("Changed on two devices: %d. Pick which to keep in RomM, then sync again.", r.conflicts))
	}
	if r.needPlay > 0 {
		lines = append(lines, fmt.Sprintf("Waiting for a first play: %d. Start the game once, then sync again.", r.needPlay))
	}
	if r.failed > 0 {
		lines = append(lines, fmt.Sprintf("Failed: %d. %v", r.failed, r.firstError))
	}
	if len(lines) == 0 {
		return "Your saves are already in sync.\n"
	}
	return strings.Join(lines, "\n") + "\n"
}

// gamesOnCard lists the RomM games found in their Bloom folders, by id.
func gamesOnCard(ctx context.Context, client *romm.Client, dirs *bloom.RomDirs) (map[int]cardGame, error) {
	platforms, err := client.Platforms(ctx)
	if err != nil {
		return nil, err
	}
	games := map[int]cardGame{}
	for _, platform := range platforms {
		dir := dirs.For(platform.Keys()...)
		if dir == "" || platform.ROMCount == 0 {
			continue
		}
		for offset := 0; ; offset += romPageSize {
			page, err := client.Roms(ctx, romm.RomQuery{PlatformID: platform.ID, Offset: offset, Limit: romPageSize})
			if err != nil {
				return nil, err
			}
			for _, rom := range page.Items {
				if !install.Installed(rom, dir) {
					continue
				}
				stem := rom.FsName
				if !rom.HasMultipleFiles {
					stem = strings.TrimSuffix(stem, filepath.Ext(stem))
				}
				games[rom.ID] = cardGame{rom: rom, dir: dir, stem: stem}
			}
			if len(page.Items) < romPageSize || offset+romPageSize >= page.Total {
				break
			}
		}
	}
	return games, nil
}

// matchSaves pairs each save with its game, by id. Saves of games RomM does
// not know stay on the card untouched.
func matchSaves(e env, found []bloom.SaveFile, games map[int]cardGame) (map[int]cardSave, error) {
	byStem := map[string][]cardGame{}
	for _, game := range games {
		byStem[game.stem] = append(byStem[game.stem], game)
	}
	saves := map[int]cardSave{}
	for _, file := range found {
		game, ok := pickGame(e, file, byStem[file.Stem])
		if !ok {
			continue
		}
		info, err := os.Stat(file.Path)
		if err != nil {
			return nil, err
		}
		// A game played on two cores has a save in each folder. The slot
		// holds one save, so the one played last speaks for the game.
		if have, ok := saves[game.rom.ID]; ok && !info.ModTime().After(have.UpdatedAt) {
			continue
		}
		hash, err := md5File(file.Path)
		if err != nil {
			return nil, err
		}
		saves[game.rom.ID] = cardSave{path: file.Path, LocalSave: romm.LocalSave{
			RomID:         game.rom.ID,
			FileName:      filepath.Base(file.Path),
			Slot:          romm.SyncSlot,
			Emulator:      file.Library,
			ContentHash:   hash,
			UpdatedAt:     info.ModTime().UTC(),
			FileSizeBytes: info.Size(),
		}}
	}
	return saves, nil
}

// pickGame chooses among the games a save's name fits. Two systems can hold
// a game of the same name; the save's core folder tells them apart.
func pickGame(e env, file bloom.SaveFile, candidates []cardGame) (cardGame, bool) {
	if len(candidates) == 1 {
		return candidates[0], true
	}
	for _, game := range candidates {
		dir := bloom.SaveDir(e.sdcardPath, e.savesPath, bloom.TagOf(game.dir))
		if dir != "" && filepath.Base(dir) == file.Library {
			return game, true
		}
	}
	return cardGame{}, false
}

// downloadSave writes a server save where Bloom reads it. It reports false,
// with no error, when the game's core has never run on this card, because
// until then only Bloom knows the folder name.
func downloadSave(ctx context.Context, client *romm.Client, e env, cfg config.Config, op romm.SyncOperation, sessionID int, saves map[int]cardSave, games map[int]cardGame) (bool, error) {
	var target string
	if save, ok := saves[op.RomID]; ok {
		target = save.path
	} else {
		game, ok := games[op.RomID]
		if !ok {
			return false, nil
		}
		dir := bloom.SaveDir(e.sdcardPath, e.savesPath, bloom.TagOf(game.dir))
		if dir == "" {
			return false, nil
		}
		target = filepath.Join(dir, game.stem+".srm")
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	if err := backupSave(target); err != nil {
		return false, fmt.Errorf("could not back up %s, so it was kept: %w", filepath.Base(target), err)
	}

	partial := filepath.Join(dir, ".grout-save.part")
	defer os.Remove(partial)
	hash := md5.New()
	err := install.WriteSynced(partial, func(w io.Writer) error {
		return client.DownloadSave(ctx, op.SaveID, cfg.DeviceID, sessionID, io.MultiWriter(w, hash))
	})
	if err != nil {
		return false, err
	}
	if err := os.Rename(partial, target); err != nil {
		return false, err
	}
	return true, client.ConfirmSave(ctx, op.SaveID, cfg.DeviceID, hex.EncodeToString(hash.Sum(nil)))
}

// backupSave copies a save into .backup/ next to it before a download
// replaces it, so a wrong pick in RomM never costs the player their game.
// Bloom does not look inside dot folders.
func backupSave(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(filepath.Base(path), ext)
	name := fmt.Sprintf("%s [%s]%s", stem, time.Now().Format("2006-01-02 150405"), ext)
	backupDir := filepath.Join(filepath.Dir(path), ".backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return err
	}
	return install.WriteSynced(filepath.Join(backupDir, name), func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func md5File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := md5.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
