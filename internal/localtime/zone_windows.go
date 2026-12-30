// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package localtime

import (
	"time"

	"golang.org/x/sys/windows"
)

// zone is as far from UTC as the system's is now.
func zone() *time.Location {
	var is windows.Timezoneinformation
	season, err := windows.GetTimeZoneInformation(&is)
	if err != nil {
		return nil
	}
	west := is.Bias
	switch season {
	case 1:
		west += is.StandardBias
	case 2:
		west += is.DaylightBias
	}
	return time.FixedZone("", -60*int(west))
}
