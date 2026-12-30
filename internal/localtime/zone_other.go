// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build !windows && (!unix || ((ios || android) && !cgo))

package localtime

import "time"

func zone() *time.Location { return nil }
