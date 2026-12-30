// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package localtime

import (
	"encoding/binary"
	"time"
)

// posix is the zone that a rule like CST-8 or CET-1CEST,M3.5.0,M10.5.0/3 is about, which a router has in /etc/TZ. The
// files of zones end with such a one, for the years after those that they have, and so it is read as the end of one
// that has none.
func posix(rule string) *time.Location {
	if rule == "" {
		return nil
	}
	head := func(times int) []byte { // of RFC 8536: a zone, and its name of four letters
		b := append([]byte("TZif2"), make([]byte, 15)...)
		for _, n := range []int{0, 0, 0, times, 1, 4} {
			b = binary.BigEndian.AppendUint32(b, uint32(n))
		}
		return b
	}
	zone := append(make([]byte, 6), "UTC\x00"...)
	b := append(head(0), zone...)
	b = append(b, head(1)...)
	b = append(binary.BigEndian.AppendUint64(b, 1<<63), 0) // from the first second that there is it is that
	b = append(b, zone...)
	z, err := time.LoadLocationFromTZData("Local", append(b, "\n"+rule+"\n"...))
	if err != nil {
		return nil
	}
	if name, _ := time.Now().In(z).Zone(); name == "UTC" && rule[0] != 'U' { // it could not be read
		return nil
	}
	return z
}
