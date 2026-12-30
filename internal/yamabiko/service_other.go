// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build !windows && !darwin && !linux

package yamabiko

import "errors"

func serviceFlags() func() bool { return func() bool { return false } }

func startWithSystem(bool) error { return errors.New("no service of this system is told this") }

func giveToUser(string) error { return nil } // there is none
