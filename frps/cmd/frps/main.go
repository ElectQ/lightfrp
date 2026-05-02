package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/proxy"
	"lightfrp/frps/internal/transport/tcp"
)

func main() {
	cfgPath := flag.String("c", "frps.toml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	log.Init(cfg.LogLevel, os.Stderr)
	log.Info("starting frps", "bind", cfg.BindAddr, "data_port", cfg.DataPort)

	ctrlLn, err := tcp.NewListener(cfg.BindAddr)
	if err != nil {
		log.Error("listen control port", "err", err)
		os.Exit(1)
	}

	dataLn, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", cfg.DataPort))
	if err != nil {
		log.Error("listen data port", "err", err)
		os.Exit(1)
	}

	a := auth.NewTokenAuth(cfg.Token)
	srv := proxy.NewServer(cfg, a, ctrlLn, dataLn)

	if err := srv.Run(context.Background()); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
