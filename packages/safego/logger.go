package safego

import (
	"context"
	"log/slog"
)

var _logger Logger

type Logger interface {
	ErrorContext(ctx context.Context, msg string, args ...any)
}

func SetLogger(l Logger) {
	_logger = l
}

func logger() Logger {
	if _logger == nil {
		return slog.Default()
	}
	return _logger
}
