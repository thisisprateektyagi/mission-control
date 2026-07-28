package config

import (
	"time"

	"mission-control/internal/utils"
)

type CommanderConfig struct {
	AMQPURL         string
	HTTPAddr        string
	JWTSecret       string
	BootstrapSecret string
	TokenTTL        time.Duration
}

func LoadCommander() CommanderConfig {
	return CommanderConfig{
		AMQPURL:         utils.Env("AMQP_URL", "amqp://guest:guest@rabbitmq:5672/"),
		HTTPAddr:        utils.Env("HTTP_ADDR", ":8080"),
		JWTSecret:       utils.Env("JWT_SECRET", "devsecret-change-me"),
		BootstrapSecret: utils.Env("BOOTSTRAP_SECRET", "boot-devsecret"),
		TokenTTL:        time.Duration(utils.Env("TOKEN_TTL_SECONDS", 30)) * time.Second,
	}
}

type SoldierConfig struct {
	AMQPURL         string
	CommanderURL    string
	BootstrapSecret string
	Workers         int
	MinDelay        time.Duration
	MaxDelay        time.Duration
	SuccessP        float64
}

func LoadSoldier() SoldierConfig {
	return SoldierConfig{
		AMQPURL:         utils.Env("AMQP_URL", "amqp://guest:guest@rabbitmq:5672/"),
		CommanderURL:    utils.Env("COMMANDER_URL", "http://commander:8080"),
		BootstrapSecret: utils.Env("BOOTSTRAP_SECRET", "boot-devsecret"),
		Workers:         utils.Env("SOLDIER_WORKERS", 4),
		MinDelay:        time.Duration(utils.Env("MIN_DELAY_SECONDS", 5)) * time.Second,
		MaxDelay:        time.Duration(utils.Env("MAX_DELAY_SECONDS", 15)) * time.Second,
		SuccessP:        utils.Env("SUCCESS_PROBABILITY", 0.9),
	}
}
