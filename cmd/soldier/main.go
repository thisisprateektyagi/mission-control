package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"mission-control/internal/config"
	"mission-control/internal/logger"
	"mission-control/internal/mq"
	"mission-control/internal/soldier"
)

func main() {
	cfg := config.LoadSoldier()
	log := logger.New("soldier")

	host, _ := os.Hostname()
	if host == "" {
		host = "unknown"
	}
	soldierID := fmt.Sprintf("soldier-%s", host)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tokens := &soldier.TokenManager{
		CommanderURL:    cfg.CommanderURL,
		SoldierID:       soldierID,
		BootstrapSecret: cfg.BootstrapSecret,
		Log:             log,
	}
	if err := tokens.Start(ctx); err != nil {
		log.Error("token manager", "err", err)
		os.Exit(1)
	}

	conn, err := mq.Dial(cfg.AMQPURL)
	if err != nil {
		log.Error("amqp dial", "err", err)
		os.Exit(1)
	}
	defer conn.Close()

	setupCh, err := conn.Channel()
	if err != nil {
		log.Error("open channel", "err", err)
		os.Exit(1)
	}
	if err := mq.DeclareTopology(setupCh); err != nil {
		log.Error("declare topology", "err", err)
		os.Exit(1)
	}
	_ = setupCh.Close()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		log.Info("shutdown signal received")
		cancel()
	}()

	poolCfg := soldier.PoolConfig{
		SoldierID: soldierID,
		Workers:   cfg.Workers,
		Conn:      conn,
		Tokens:    tokens,
		MinDelay:  cfg.MinDelay,
		MaxDelay:  cfg.MaxDelay,
		SuccessP:  cfg.SuccessP,
		Log:       log,
	}
	if err := soldier.RunPool(ctx, poolCfg); err != nil {
		log.Error("pool", "err", err)
		os.Exit(1)
	}
	log.Info("soldier shutdown complete")
}
