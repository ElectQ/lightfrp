// frps/internal/log/log.go
package log

import (
	"io"
	"log/slog"
	"os"
)

var logger *slog.Logger

func Init(level string, w io.Writer) {
	if w == nil {
		w = os.Stderr
	}
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	logger = slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: l}))
}

func Debug(msg string, args ...any) { logger.Debug(msg, args...) }
func Info(msg string, args ...any)  { logger.Info(msg, args...) }
func Warn(msg string, args ...any)  { logger.Warn(msg, args...) }
func Error(msg string, args ...any) { logger.Error(msg, args...) }

func init() {
	Init("info", os.Stderr)
}
