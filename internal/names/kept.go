// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import "strings"

// Under says whether name is suffix, or under it.
func Under(name, suffix string) bool {
	return suffix != "" && (name == suffix || strings.HasSuffix(name, "."+suffix))
}

// Kept says whether name decodes to the local bus: it is under one that the internet is not to have (RFC 6762 appendix G, RFC 8375, and .internal):
// if anybody knows it, it is a network that the machine is in.
func Kept(name string) bool {
	rest, last := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		rest, last = name[:i], name[i+1:]
	}
	switch last {
	case "lan", "home", "corp", "local", "internal", "intranet", "private", "localdomain":
		return true
	}
	return last == "arpa" && Under(rest, "home")
}
