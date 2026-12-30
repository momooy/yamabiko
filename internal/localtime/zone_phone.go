// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build (ios || android) && cgo

package localtime

/*
#include <time.h>

static long east(void) {
	time_t now = time(0);
	struct tm here;
	tzset();
	return localtime_r(&now, &here) ? here.tm_gmtoff : 0;
}
*/
import "C"

import "time"

// zone is as far from UTC as the system's is now.
func zone() *time.Location { return time.FixedZone("", int(C.east())) }
