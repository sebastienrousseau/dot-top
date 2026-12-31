// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"

	"github.com/sebastienrousseau/dot-top/internal/collect/mac"
)

const slow = 10

var signals = map[Action]unix.Signal{End: unix.SIGTERM, Force: unix.SIGKILL, Suspend: unix.SIGSTOP, Resume: unix.SIGCONT}

// Do performs an action on a process, if it still is the one that was shown.
//
// macOS has no descriptor for a process as Linux has, so a moment stays
// between the look at its start time and the signal. It hands out PIDs in
// turn, up to 99999, before it uses one again: in that moment all of them
// would have to be used up.
func Do(t Target, a Action) error {
	if t.PID <= 1 || t.PID == os.Getpid() {
		return ErrProtected
	}
	s, ok := signals[a]
	if !ok && a != Slow {
		return fmt.Errorf("no such action: %d", a)
	}
	if start, err := mac.StartOf(t.PID); err != nil || start != t.Start {
		return ErrGone
	}
	if a == Slow {
		return known(unix.Setpriority(unix.PRIO_PROCESS, t.PID, slow))
	}
	return known(unix.Kill(t.PID, s))
}

func known(err error) error {
	if errors.Is(err, unix.ESRCH) {
		return ErrGone
	}
	return err
}
