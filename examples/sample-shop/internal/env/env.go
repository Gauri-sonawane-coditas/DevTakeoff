// Package env contains small helpers for reading configuration.
package env

import "os"

// String returns the value of key, or fallback when it is not set.
func String(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
