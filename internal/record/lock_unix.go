//go:build unix

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package record

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// exclusive takes the lock. The system lets it go when the program ends, in
// whatever way.
func exclusive(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) // #nosec G115 -- a descriptor is small
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}
