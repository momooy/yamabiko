// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build unix && !ios && !android

package localtime

import (
	"bytes"
	"os"
	"time"
)

// zone is the system's, but where the program was given one of its own.
func zone() *time.Location {
	if _, given := os.LookupEnv("TZ"); given {
		return nil
	}
	if b, err := os.ReadFile("/etc/localtime"); err == nil {
		if z, err := time.LoadLocationFromTZData("Local", b); err == nil {
			return z
		}
	}
	b, _ := os.ReadFile("/etc/TZ")
	return posix(string(bytes.TrimSpace(b)))
}
