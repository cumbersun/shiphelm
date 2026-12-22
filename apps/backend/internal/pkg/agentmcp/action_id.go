package agentmcp

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrInvalidActionID = errors.New("invalid agent action id")

func ParseActionIDIssuedAt(actionID string) (time.Time, error) {
	parts := strings.Split(strings.TrimSpace(actionID), "_")
	if len(parts) != 3 || parts[0] != "act" {
		return time.Time{}, ErrInvalidActionID
	}
	milliseconds, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || milliseconds <= 0 || len(parts[1]) != 13 {
		return time.Time{}, fmt.Errorf("%w: timestamp", ErrInvalidActionID)
	}
	if _, err := uuid.Parse(parts[2]); err != nil {
		return time.Time{}, fmt.Errorf("%w: uuid", ErrInvalidActionID)
	}
	return time.UnixMilli(milliseconds).UTC(), nil
}
