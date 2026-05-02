// frps/internal/config/config.go
package config

import (
	"fmt"

	"github.com/BurntSushi/toml"
)

type ServerConfig struct {
	BindAddr string         `toml:"bind_addr"`
	DataPort int            `toml:"data_port"`
	Token    string         `toml:"token"`
	LogLevel string         `toml:"log_level"`
	Tunnels  []TunnelConfig `toml:"tunnel"`
}

type TunnelConfig struct {
	Name       string `toml:"name"`
	RemotePort int    `toml:"remote_port"`
}

func Load(path string) (*ServerConfig, error) {
	var cfg ServerConfig
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("token is required")
	}
	if cfg.BindAddr == "" {
		cfg.BindAddr = "0.0.0.0:7000"
	}
	if cfg.DataPort == 0 {
		cfg.DataPort = 7001
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "info"
	}
	return &cfg, nil
}
