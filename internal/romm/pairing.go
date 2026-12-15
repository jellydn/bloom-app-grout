package romm

import (
	"context"
	"errors"
	"net/http"
)

// Device pairing (RomM 5.0+): the device opens a request, shows its approval
// link as a QR code, and polls until someone approves it in RomM's web UI.
// Nothing has to be typed on the handheld beyond the server address.

// PairingScopes are what this app uses: browsing, downloading games and
// BIOS files, and save sync (assets.* for saves, devices.* for the sync
// session and this handheld's sync record). RomM refuses users.* scopes for
// devices, so me.read is how the app learns whose account it is.
var PairingScopes = []string{
	"me.read", "platforms.read", "roms.read", "firmware.read",
	"assets.read", "assets.write", "devices.read", "devices.write",
}

type PairingRequest struct {
	ClientDeviceIdentifier string   `json:"client_device_identifier"`
	Name                   string   `json:"name"`
	Client                 string   `json:"client"`
	Platform               string   `json:"platform,omitempty"`
	RequestedScopes        []string `json:"requested_scopes"`
}

type Pairing struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	// VerificationPathComplete is relative, with the code already in its
	// query, so the client joins it with the address it reached the server on.
	VerificationPathComplete string `json:"verification_path_complete"`
	ExpiresIn                int    `json:"expires_in"`
	Interval                 int    `json:"interval"`
}

func (c *Client) StartPairing(ctx context.Context, req PairingRequest) (Pairing, error) {
	var p Pairing
	err := c.call(ctx, http.MethodPost, "/api/auth/device/init", nil, req, &p)
	return p, err
}

// VerificationURL is the link the QR code carries.
func (c *Client) VerificationURL(p Pairing) string {
	return c.baseURL + p.VerificationPathComplete
}

// Poll states the server reports as a 400 with a detail word. They are steps
// of the flow, not failures.
var (
	ErrPairingPending  = errors.New("authorization_pending")
	ErrPairingSlowDown = errors.New("slow_down")
	ErrPairingDenied   = errors.New("the pairing was declined in RomM")
	ErrPairingExpired  = errors.New("the pairing request expired; start again")
)

// PairedDevice is what an approved pairing yields: a token bound to the
// device entry RomM made for this handheld. Sync calls name that entry.
type PairedDevice struct {
	AccessToken string `json:"access_token"`
	DeviceID    string `json:"device_id"`
}

// PollPairing asks once whether the request has been answered and returns
// the token when it was approved.
func (c *Client) PollPairing(ctx context.Context, deviceCode string) (PairedDevice, error) {
	var resp PairedDevice
	err := c.call(ctx, http.MethodPost, "/api/auth/device/token", nil, map[string]string{"device_code": deviceCode}, &resp)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusBadRequest {
		switch se.Detail {
		case "authorization_pending":
			return resp, ErrPairingPending
		case "slow_down":
			return resp, ErrPairingSlowDown
		case "access_denied":
			return resp, ErrPairingDenied
		case "expired_token":
			return resp, ErrPairingExpired
		}
	}
	if err != nil {
		return resp, err
	}
	if resp.AccessToken == "" {
		return resp, errors.New("the server approved the pairing without a token")
	}
	return resp, nil
}
