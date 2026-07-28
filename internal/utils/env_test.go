package utils

import (
	"testing"
	"time"
)

func TestEnvString(t *testing.T) {
	t.Setenv("MC_TEST_STR", "hello")
	if got := Env("MC_TEST_STR", "default"); got != "hello" {
		t.Errorf("Env string = %q, want %q", got, "hello")
	}
}

func TestEnvStringDefaultWhenUnset(t *testing.T) {
	if got := Env("MC_TEST_UNSET", "fallback"); got != "fallback" {
		t.Errorf("Env(unset) = %q, want %q", got, "fallback")
	}
}

func TestEnvStringDefaultWhenEmpty(t *testing.T) {
	t.Setenv("MC_TEST_EMPTY", "")
	if got := Env("MC_TEST_EMPTY", "fallback"); got != "fallback" {
		t.Errorf("Env(empty) = %q, want %q", got, "fallback")
	}
}

func TestEnvInt(t *testing.T) {
	t.Setenv("MC_TEST_INT", "42")
	if got := Env("MC_TEST_INT", 0); got != 42 {
		t.Errorf("Env int = %d, want 42", got)
	}
}

func TestEnvIntFallsBackOnParseError(t *testing.T) {
	t.Setenv("MC_TEST_INT_BAD", "not-a-number")
	if got := Env("MC_TEST_INT_BAD", 7); got != 7 {
		t.Errorf("Env(bad int) = %d, want 7 (default)", got)
	}
}

func TestEnvFloat(t *testing.T) {
	t.Setenv("MC_TEST_FLOAT", "0.42")
	if got := Env("MC_TEST_FLOAT", 0.0); got != 0.42 {
		t.Errorf("Env float = %v, want 0.42", got)
	}
}

func TestEnvBool(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"true", true},
		{"1", true},
		{"false", false},
		{"0", false},
	}
	for _, tc := range tests {
		t.Setenv("MC_TEST_BOOL", tc.in)
		if got := Env("MC_TEST_BOOL", !tc.want); got != tc.want {
			t.Errorf("Env(bool=%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestEnvDuration(t *testing.T) {
	// time.Duration satisfies ~int64 in the Envable set, and Env's type
	// switch routes it through time.ParseDuration.
	t.Setenv("MC_TEST_DUR", "500ms")
	if got := Env("MC_TEST_DUR", time.Second); got != 500*time.Millisecond {
		t.Errorf("Env(duration) = %v, want 500ms", got)
	}
}

func TestEnvDurationFallsBackOnParseError(t *testing.T) {
	t.Setenv("MC_TEST_DUR_BAD", "not-a-duration")
	def := 3 * time.Second
	if got := Env("MC_TEST_DUR_BAD", def); got != def {
		t.Errorf("Env(bad duration) = %v, want %v", got, def)
	}
}
