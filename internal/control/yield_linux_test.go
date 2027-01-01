// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

import (
	"errors"
	"os"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/sebastienrousseau/dot-top/internal/collect/procfs"
)

// Do refuses the program itself; yield does not, so the test slows itself: it
// has several threads, and Linux keeps a priority for each.
func TestEveryThreadYields(t *testing.T) {
	self := os.Getpid()
	start, err := procfs.StartOf(proc, self)
	if err != nil {
		t.Fatal(err)
	}
	if err := yield(Target{PID: self, Start: start + 1}); !errors.Is(err, ErrGone) {
		t.Errorf("another process with this PID: %v", err)
	}
	threads, err := os.ReadDir("/proc/self/task")
	if err != nil || len(threads) < 2 {
		t.Fatalf("%d threads: %v", len(threads), err)
	}
	if err := yield(Target{PID: self, Start: start}); err != nil {
		t.Fatal(err)
	}
	for _, e := range threads {
		id, err := strconv.Atoi(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		// The system call returns 20 less the priority.
		if got, err := unix.Getpriority(unix.PRIO_PROCESS, id); err == nil && got != 20-slow {
			t.Errorf("thread %d has %d, want %d", id, got, 20-slow)
		}
	}
}

func TestAnothersProcessIsRefusedByTheSystem(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may slow everything")
	}
	start, err := procfs.StartOf(proc, 1)
	if err != nil {
		t.Skip(err)
	}
	if err := yield(Target{PID: 1, Start: start}); err == nil || errors.Is(err, ErrGone) {
		t.Errorf("the first process: %v", err)
	}
}
