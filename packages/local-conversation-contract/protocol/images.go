package protocol

import (
	"encoding/hex"
	"errors"
	"strings"
)

const MaxImageBytes = 10 * 1024 * 1024
const MaxRequestImages = 6

// ID is a random 256-bit read capability, not a filesystem path. Never log it.
type ImageRef struct {
	ID        string `json:"id"`
	GatewayID string `json:"gateway_id"`
	Name      string `json:"name"`
	MIMEType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
}

func (ref ImageRef) Validate() error {
	raw, err := hex.DecodeString(ref.ID)
	if err != nil || len(raw) != 32 || ref.ID != strings.ToLower(ref.ID) || ref.GatewayID == "" || len(ref.GatewayID) > 128 || len(ref.Name) > 200 || ref.SizeBytes <= 0 || ref.SizeBytes > MaxImageBytes || (ref.MIMEType != "image/png" && ref.MIMEType != "image/jpeg") {
		return errors.New("invalid image reference")
	}
	return nil
}
