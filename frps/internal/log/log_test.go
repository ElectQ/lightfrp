// frps/internal/log/log_test.go
package log_test

import (
	"bytes"
	"strings"
	"testing"

	"lightfrp/frps/internal/log"
)

func TestLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	log.Init("warn", &buf)

	log.Debug("debug-msg")
	log.Info("info-msg")
	log.Warn("warn-msg")
	log.Error("error-msg")

	out := buf.String()
	if strings.Contains(out, "debug-msg") {
		t.Errorf("debug leaked through warn filter: %s", out)
	}
	if strings.Contains(out, "info-msg") {
		t.Errorf("info leaked through warn filter: %s", out)
	}
	if !strings.Contains(out, "warn-msg") {
		t.Errorf("warn missing from output: %s", out)
	}
	if !strings.Contains(out, "error-msg") {
		t.Errorf("error missing from output: %s", out)
	}
}

func TestDefaultLevelIsInfo(t *testing.T) {
	var buf bytes.Buffer
	log.Init("", &buf)
	log.Debug("hidden")
	log.Info("visible")
	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Errorf("debug leaked through default info filter")
	}
	if !strings.Contains(out, "visible") {
		t.Errorf("info missing with default level")
	}
}
