package utils

import (
	"log"
	"os"
	"strconv"
	"time"
)

// Envable is the set of concrete config types we know how to read out of
// the environment. Adding a new type here requires a matching branch in
// Env's type switch.
// The ~int64 term covers time.Duration (defined as `type Duration int64`);
// Env's runtime type switch routes it to time.ParseDuration.
type Envable interface {
	~string | ~int | ~int64 | ~float64 | ~bool
}

// Env returns the environment value for key parsed into T, or def if the
// variable is unset or empty. Parse failures fall back to def and log a
// warning — config loading stays lenient so a bad env var can't take the
// service down at startup.
//
// For time.Duration, the value is parsed with time.ParseDuration
// ("30s", "500ms"), not as a raw integer of seconds.
func Env[T Envable](key string, def T) T {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return def
	}

	// The switch reads T's dynamic type via the def parameter so the
	// compiler picks one arm per instantiation.
	switch any(def).(type) {
	case string:
		return any(raw).(T)
	case int:
		if v, err := strconv.Atoi(raw); err == nil {
			return any(v).(T)
		}
	case int64:
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return any(v).(T)
		}
	case float64:
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			return any(v).(T)
		}
	case bool:
		if v, err := strconv.ParseBool(raw); err == nil {
			return any(v).(T)
		}
	case time.Duration:
		if v, err := time.ParseDuration(raw); err == nil {
			return any(v).(T)
		}
	}
	log.Printf("env %s: could not parse %q as %T, using default %v", key, raw, def, def)
	return def
}
