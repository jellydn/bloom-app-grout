package romm

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Save sync follows RomM's sync API: the device lists the saves it holds,
// the server answers with one operation per save, and the device carries
// them out inside a session it closes at the end.

// MaxSyncRomIDs is the most ROM ids one negotiation may scope to.
const MaxSyncRomIDs = 500

// SyncSlot is the one slot this app uses. Saves pair on (rom, slot), so a
// fixed name keeps one game's battery save in step across devices; Grout on
// other handhelds uses the same name.
const SyncSlot = "autosave"

type LocalSave struct {
	RomID         int       `json:"rom_id"`
	FileName      string    `json:"file_name"`
	Slot          string    `json:"slot"`
	Emulator      string    `json:"emulator,omitempty"`
	ContentHash   string    `json:"content_hash"`
	UpdatedAt     time.Time `json:"updated_at"`
	FileSizeBytes int64     `json:"file_size_bytes"`
}

type negotiateRequest struct {
	DeviceID string      `json:"device_id"`
	Saves    []LocalSave `json:"saves"`
	RomIDs   []int       `json:"rom_ids"`
}

type SyncOperation struct {
	// Action is upload, download, conflict, delete, or no_op.
	Action            string `json:"action"`
	RomID             int    `json:"rom_id"`
	SaveID            int    `json:"save_id"`
	FileName          string `json:"file_name"`
	Emulator          string `json:"emulator"`
	Reason            string `json:"reason"`
	ServerContentHash string `json:"server_content_hash"`
}

type SyncPlan struct {
	SessionID  int             `json:"session_id"`
	Operations []SyncOperation `json:"operations"`
}

// NegotiateSync sends the saves on the card. romIDs are the games on the
// card, so the server offers downloads only for those.
func (c *Client) NegotiateSync(ctx context.Context, deviceID string, saves []LocalSave, romIDs []int) (SyncPlan, error) {
	var plan SyncPlan
	body := negotiateRequest{DeviceID: deviceID, Saves: saves, RomIDs: romIDs}
	if body.Saves == nil {
		body.Saves = []LocalSave{}
	}
	err := c.call(ctx, http.MethodPost, "/api/sync/negotiate", nil, body, &plan)
	return plan, err
}

func (c *Client) CompleteSync(ctx context.Context, sessionID, completed, failed int) error {
	body := map[string]int{"operations_completed": completed, "operations_failed": failed}
	path := "/api/sync/sessions/" + strconv.Itoa(sessionID) + "/complete"
	return c.call(ctx, http.MethodPost, path, nil, body, &struct{}{})
}

// UploadSave sends a save file into the sync slot. The server answers 409
// when it holds a newer save this device has not seen.
func (c *Client) UploadSave(ctx context.Context, save LocalSave, path, deviceID string, sessionID int) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("saveFile", filepath.Base(path))
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, file); err != nil {
		return err
	}
	if err := form.Close(); err != nil {
		return err
	}

	params := url.Values{
		"rom_id":       {strconv.Itoa(save.RomID)},
		"slot":         {SyncSlot},
		"device_id":    {deviceID},
		"content_hash": {save.ContentHash},
		"session_id":   {strconv.Itoa(sessionID)},
	}
	if save.Emulator != "" {
		params.Set("emulator", save.Emulator)
	}
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodPost, "/api/saves", params, nil)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(&body)
	req.ContentLength = int64(body.Len())
	req.Header.Set("Content-Type", form.FormDataContentType())
	return c.send(req, &struct{}{})
}

// DownloadSave streams a save's content to w. optimistic=false keeps the
// server from marking this device as up to date before ConfirmSave, so a
// download cut off halfway is offered again next time.
func (c *Client) DownloadSave(ctx context.Context, saveID int, deviceID string, sessionID int, w io.Writer) error {
	params := url.Values{
		"device_id":  {deviceID},
		"session_id": {strconv.Itoa(sessionID)},
		"optimistic": {"false"},
	}
	path := "/api/saves/" + strconv.Itoa(saveID) + "/content?" + params.Encode()
	return c.download(ctx, path, 0, w, func(int64, int64) {})
}

// ConfirmSave tells the server the save is on the card, with the hash of
// what was written.
func (c *Client) ConfirmSave(ctx context.Context, saveID int, deviceID, contentHash string) error {
	body := map[string]string{"device_id": deviceID, "content_hash": contentHash}
	path := "/api/saves/" + strconv.Itoa(saveID) + "/downloaded"
	return c.call(ctx, http.MethodPost, path, nil, body, &struct{}{})
}

func IsConflict(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusConflict
}

func IsForbidden(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusForbidden
}
