package config

import (
	"testing"
	"time"
)

func TestLoadCommander(t *testing.T) {
	// Each case sets the four commander-specific env vars, then asserts
	// the loaded config. Setting a var to "" exercises the fallback path
	// in utils.Env (which treats empty as unset).
	tests := []struct {
		name     string
		env      map[string]string
		wantAddr string
		wantJWT  string
		wantBoot string
		wantTTL  time.Duration
	}{
		{
			name:     "all defaults when env is empty",
			env:      map[string]string{"AMQP_URL": "", "HTTP_ADDR": "", "JWT_SECRET": "", "BOOTSTRAP_SECRET": "", "TOKEN_TTL_SECONDS": ""},
			wantAddr: ":8080",
			wantJWT:  "devsecret-change-me",
			wantBoot: "boot-devsecret",
			wantTTL:  30 * time.Second,
		},
		{
			name: "all overridden",
			env: map[string]string{
				"AMQP_URL":          "amqp://user:pass@broker:5672/",
				"HTTP_ADDR":         ":9090",
				"JWT_SECRET":        "prod-secret",
				"BOOTSTRAP_SECRET":  "prod-boot",
				"TOKEN_TTL_SECONDS": "120",
			},
			wantAddr: ":9090",
			wantJWT:  "prod-secret",
			wantBoot: "prod-boot",
			wantTTL:  120 * time.Second,
		},
		{
			name:     "invalid TTL falls through to default (parse error) — utils.Env logs and returns def",
			env:      map[string]string{"TOKEN_TTL_SECONDS": "not-a-number"},
			wantAddr: ":8080",
			wantJWT:  "devsecret-change-me",
			wantBoot: "boot-devsecret",
			wantTTL:  30 * time.Second,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg := LoadCommander()
			if cfg.HTTPAddr != tc.wantAddr {
				t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, tc.wantAddr)
			}
			if cfg.JWTSecret != tc.wantJWT {
				t.Errorf("JWTSecret = %q, want %q", cfg.JWTSecret, tc.wantJWT)
			}
			if cfg.BootstrapSecret != tc.wantBoot {
				t.Errorf("BootstrapSecret = %q, want %q", cfg.BootstrapSecret, tc.wantBoot)
			}
			if cfg.TokenTTL != tc.wantTTL {
				t.Errorf("TokenTTL = %v, want %v", cfg.TokenTTL, tc.wantTTL)
			}
		})
	}
}

func TestLoadSoldier(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		wantCmdr    string
		wantBoot    string
		wantWorkers int
		wantMin     time.Duration
		wantMax     time.Duration
		wantSuccP   float64
	}{
		{
			name:        "all defaults when env is empty",
			env:         map[string]string{"AMQP_URL": "", "COMMANDER_URL": "", "BOOTSTRAP_SECRET": "", "SOLDIER_WORKERS": "", "MIN_DELAY_SECONDS": "", "MAX_DELAY_SECONDS": "", "SUCCESS_PROBABILITY": ""},
			wantCmdr:    "http://commander:8080",
			wantBoot:    "boot-devsecret",
			wantWorkers: 4,
			wantMin:     5 * time.Second,
			wantMax:     15 * time.Second,
			wantSuccP:   0.9,
		},
		{
			name: "all overridden",
			env: map[string]string{
				"COMMANDER_URL":       "http://cmd.internal:8080",
				"BOOTSTRAP_SECRET":    "prod-boot",
				"SOLDIER_WORKERS":     "16",
				"MIN_DELAY_SECONDS":   "1",
				"MAX_DELAY_SECONDS":   "3",
				"SUCCESS_PROBABILITY": "0.5",
			},
			wantCmdr:    "http://cmd.internal:8080",
			wantBoot:    "prod-boot",
			wantWorkers: 16,
			wantMin:     1 * time.Second,
			wantMax:     3 * time.Second,
			wantSuccP:   0.5,
		},
		{
			name:        "invalid float falls through to default",
			env:         map[string]string{"SUCCESS_PROBABILITY": "not-a-float"},
			wantCmdr:    "http://commander:8080",
			wantBoot:    "boot-devsecret",
			wantWorkers: 4,
			wantMin:     5 * time.Second,
			wantMax:     15 * time.Second,
			wantSuccP:   0.9,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg := LoadSoldier()
			if cfg.CommanderURL != tc.wantCmdr {
				t.Errorf("CommanderURL = %q, want %q", cfg.CommanderURL, tc.wantCmdr)
			}
			if cfg.BootstrapSecret != tc.wantBoot {
				t.Errorf("BootstrapSecret = %q, want %q", cfg.BootstrapSecret, tc.wantBoot)
			}
			if cfg.Workers != tc.wantWorkers {
				t.Errorf("Workers = %d, want %d", cfg.Workers, tc.wantWorkers)
			}
			if cfg.MinDelay != tc.wantMin {
				t.Errorf("MinDelay = %v, want %v", cfg.MinDelay, tc.wantMin)
			}
			if cfg.MaxDelay != tc.wantMax {
				t.Errorf("MaxDelay = %v, want %v", cfg.MaxDelay, tc.wantMax)
			}
			if cfg.SuccessP != tc.wantSuccP {
				t.Errorf("SuccessP = %v, want %v", cfg.SuccessP, tc.wantSuccP)
			}
		})
	}
}
