package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mission-control/internal/commander"
	"mission-control/internal/config"
	"mission-control/internal/logger"
	"mission-control/internal/mq"
)

func main() {
	cfg := config.LoadCommander()
	log := logger.New("commander")

	conn, err := mq.Dial(cfg.AMQPURL)
	if err != nil {
		log.Error("amqp dial", "err", err)
		os.Exit(1)
	}
	defer conn.Close()

	pubCh, err := conn.Channel()
	if err != nil {
		log.Error("open publish channel", "err", err)
		os.Exit(1)
	}
	defer pubCh.Close()

	consCh, err := conn.Channel()
	if err != nil {
		log.Error("open consume channel", "err", err)
		os.Exit(1)
	}
	defer consCh.Close()

	if err := mq.DeclareTopology(pubCh); err != nil {
		log.Error("declare topology", "err", err)
		os.Exit(1)
	}

	store := commander.NewMemoryStore()
	publisher := commander.NewOrderPublisher(pubCh)
	svc := commander.NewMissionService(store, publisher)
	issuer := &commander.Issuer{
		Secret:          cfg.JWTSecret,
		BootstrapSecret: cfg.BootstrapSecret,
		TTL:             cfg.TokenTTL,
		Log:             log,
	}
	handlers := &commander.Handlers{Service: svc, Issuer: issuer, Log: log}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	consumer := &commander.StatusConsumer{Ch: consCh, Service: svc, Secret: cfg.JWTSecret, Log: log}
	go func() {
		if err := consumer.Run(ctx); err != nil {
			log.Error("status consumer stopped", "err", err)
		}
	}()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           commander.NewMux(handlers),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Info("commander listening", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server", "err", err)
			os.Exit(1)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Info("shutdown signal received")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)
	cancel()
}
