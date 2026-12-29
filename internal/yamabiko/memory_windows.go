// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import "golang.org/x/sys/windows"

// untouched has the program's pages leave its working set. Those in use are back as
// they are touched, from memory still.
func untouched() {
	_ = windows.SetProcessWorkingSetSizeEx(windows.CurrentProcess(), ^uintptr(0), ^uintptr(0), 0)
}
