// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/sebastienrousseau/dot-top/internal/collect/procfs"
)

const (
	proc = "/proc"
	slow = 10
)

var signals = map[Action]unix.Signal{End: unix.SIGTERM, Force: unix.SIGKILL, Suspend: unix.SIGSTOP, Resume: unix.SIGCONT}

// Do performs an action on a process, if it still is the one that was shown.
func Do(t Target, a Action) error {
	if t.PID <= 1 || t.PID == os.Getpid() {
		return ErrProtected
	}
	// The descriptor stands for one process for good, whatever happens to
	// its PID. So the start time is read after it is open, not before.
	fd, err := unix.PidfdOpen(t.PID, 0)
	if err != nil {
		return known(err)
	}
	defer func() { _ = unix.Close(fd) }()
	if start, err := procfs.StartOf(proc, t.PID); err != nil || start != t.Start {
		return ErrGone
	}
	if a == Slow {
		return yield(t)
	}
	s, ok := signals[a]
	if !ok {
		return fmt.Errorf("no such action: %d", a)
	}
	return known(unix.PidfdSendSignal(fd, s, nil, 0))
}

// yield lowers the priority of every thread: Linux keeps one for each. It
// only knows threads by number, so the process is looked at again after each.
func yield(t Target) error {
	threads, err := os.ReadDir(proc + "/" + strconv.Itoa(t.PID) + "/task")
	if err != nil {
		return ErrGone
	}
	for _, e := range threads {
		if start, err := procfs.StartOf(proc, t.PID); err != nil || start != t.Start {
			return ErrGone
		}
		id, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if err := unix.Setpriority(unix.PRIO_PROCESS, id, slow); err != nil && !errors.Is(err, unix.ESRCH) {
			return known(err)
		}
	}
	return nil
}

func known(err error) error {
	if errors.Is(err, unix.ESRCH) {
		return ErrGone
	}
	return err
}
