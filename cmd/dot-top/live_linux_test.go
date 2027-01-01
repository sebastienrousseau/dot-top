// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openPair gives both ends of a new pseudo-terminal.
func openPair(t *testing.T) (main, program *os.File) {
	t.Helper()
	main, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	fd := int(main.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	program, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	return main, program
}

func processes(t *testing.T) int { return count(t, "/proc/[0-9]*") }

// filesOf is how many files, pipes and sockets a process has open.
func filesOf(t *testing.T, pid int) int { return count(t, fmt.Sprintf("/proc/%d/fd/*", pid)) }

func count(t *testing.T, pattern string) int {
	t.Helper()
	there, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return len(there)
}

// memoryOf is the memory that a process itself has and the most it had, in
// KiB. What wait tells is no answer: that is the most of any program it ever
// started, and dot, which is asked every five minutes what was spent, is larger.
func memoryOf(t *testing.T, pid int) (now, peak int64) {
	t.Helper()
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]*int64{"VmRSS:": &now, "VmHWM:": &peak} {
		_, after, _ := strings.Cut(string(status), name)
		if _, err := fmt.Sscan(after, to); err != nil {
			t.Fatal(err)
		}
	}
	return now, peak
}

// usedBy adds up the processor time of all threads, to the nanosecond:
// /proc/PID/stat counts in hundredths of a second.
func usedBy(t *testing.T, pid int) time.Duration {
	t.Helper()
	files, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/schedstat", pid))
	if err != nil || len(files) == 0 {
		t.Fatalf("no threads of %d: %v", pid, err)
	}
	var sum time.Duration
	for _, f := range files {
		var ns int64
		if b, err := os.ReadFile(f); err == nil {
			_, _ = fmt.Sscan(string(b), &ns)
		}
		sum += time.Duration(ns)
	}
	return sum
}

// The whole way, by keys alone: find a process, open the menu, end it.
func TestKeysEndAProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	name := filepath.Join(t.TempDir(), "dottopvictim")
	if err := os.WriteFile(name, []byte("#!/bin/sh\nread -r x\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	victim := exec.Command(name)
	open, err := victim.StdinPipe() // it waits for a line that never comes
	if err != nil {
		t.Fatal(err)
	}
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = open.Close(); _ = victim.Process.Kill() })
	term, cmd := startLive(t, 100, 30)
	term.waitFor(t, "processes ")
	press := func(keys, then string) {
		t.Helper()
		if _, err := term.main.WriteString(keys); err != nil {
			t.Fatal(err)
		}
		term.waitFor(t, then)
	}
	press("/dottopv\r", "S dottopvictim")
	press("\r", "command   /bin/sh "+name)
	press("j", "processes 1 by")
	press("x", fmt.Sprintf("dottopvictim %d: y end", victim.Process.Pid))
	press("y", "end: done")
	if err := victim.Wait(); err == nil || victim.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Errorf("it ended with %v", err)
	}
	press("q", "\x1b[?1049l")
	if err := cmd.Wait(); err != nil {
		t.Error(err)
	}
}
