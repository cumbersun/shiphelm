package feedback

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

var ErrIdempotencyKeyRequired = errors.New("feedback requires a stable Idempotency-Key or X-Operation-Id header")

// IdempotencyKey consumes client headers only. Middleware-generated operation
// IDs cannot identify a retried request and must never be used as a fallback.
func IdempotencyKey(key, operationID string) (string, error) {
	if strings.TrimSpace(key) == "" {
		key = operationID
	}
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 128 || strings.ContainsFunc(key, unicode.IsControl) {
		return "", ErrIdempotencyKeyRequired
	}
	return key, nil
}

func RequestFingerprint(method, path string, body []byte) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	value, err := decodeCanonicalValue(decoder)
	if err != nil {
		return "", err
	}
	if _, ok := value.(map[string]any); !ok {
		return "", errors.New("request body must be a JSON object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return "", errors.New("request body contains trailing data")
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	hash.Write([]byte(strings.ToUpper(method)))
	hash.Write([]byte{0})
	hash.Write([]byte(path))
	hash.Write([]byte{0})
	hash.Write(canonical)
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Reject duplicate keys rather than hashing one value while a request parser
// accepts a different one. This applies to nested fields as well.
func decodeCanonicalValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, composite := token.(json.Delim)
	if !composite {
		return token, nil
	}
	switch delim {
	case '{':
		object := map[string]any{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("invalid JSON object key")
			}
			if _, exists := object[key]; exists {
				return nil, fmt.Errorf("duplicate JSON key %q", key)
			}
			value, err := decodeCanonicalValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		values := []any{}
		for decoder.More() {
			value, err := decodeCanonicalValue(decoder)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return values, nil
	default:
		return nil, errors.New("unexpected JSON delimiter")
	}
}
