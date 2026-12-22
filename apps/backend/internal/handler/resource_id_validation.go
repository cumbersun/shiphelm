package handler

import (
	"strings"

	"github.com/google/uuid"
)

func isNonNilUUID(input string) bool {
	parsed, err := uuid.Parse(strings.TrimSpace(input))
	return err == nil && parsed != uuid.Nil
}
