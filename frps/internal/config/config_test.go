// frps/internal/config/config_test.go
package config_test

import (
	"os"
	"testing"

	"lightfrp/frps/internal/config"
)

func writeTmp(t *testing.T, content string) string {
	t.Helper()
	f, err := os.CreateTemp("", "frps-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(content)
	f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	return f.Name()
}

func TestLoadValid(t *testing.T) {
	path := writeTmp(t, `
bind_addr = "127.0.0.1:7000"
data_port = 7001
token     = "secret"
log_level = "debug"

[[tunnel]]
name        = "ssh"
remote_port = 6000
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Token != "secret" {
		t.Errorf("token: got %q, want %q", cfg.Token, "secret")
	}
	if cfg.BindAddr != "127.0.0.1:7000" {
		t.Errorf("bind_addr: got %q", cfg.BindAddr)
	}
	if cfg.DataPort != 7001 {
		t.Errorf("data_port: got %d, want 7001", cfg.DataPort)
	}
	if len(cfg.Tunnels) != 1 || cfg.Tunnels[0].RemotePort != 6000 {
		t.Errorf("tunnels: got %+v", cfg.Tunnels)
	}
}

func TestLoadMissingToken(t *testing.T) {
	path := writeTmp(t, `bind_addr = "0.0.0.0:7000"`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for missing token, got nil")
	}
}

func TestLoadDefaults(t *testing.T) {
	path := writeTmp(t, `token = "secret"`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BindAddr != "0.0.0.0:7000" {
		t.Errorf("default bind_addr: got %q", cfg.BindAddr)
	}
	if cfg.DataPort != 7001 {
		t.Errorf("default data_port: got %d", cfg.DataPort)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("default log_level: got %q", cfg.LogLevel)
	}
}

func TestLoadBadTOML(t *testing.T) {
	path := writeTmp(t, `not valid toml ===`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for invalid TOML")
	}
}
