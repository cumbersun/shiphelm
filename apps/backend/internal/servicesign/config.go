package servicesign

import (
	"encoding/base64"
	"errors"
)

// ParseSecret accepts exactly 32 random bytes encoded as standard Base64.
func ParseSecret(value string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, errors.New("Cosignal.ServiceSecret must be Base64 encoding of 32 random bytes")
	}
	return key, nil
}
