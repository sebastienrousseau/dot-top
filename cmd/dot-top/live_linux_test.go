// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The budget of dot-top's plan (P2.8), for a 200x60 window and 600 processes.
const (
	budgetCPU    = 1.0      // percent of one core
	budgetMemory = 20 << 10 // KiB, the most it ever had
)

// terminal is a pseudo-terminal: what is written in main is typed.
type terminal struct {
	main *os.File
	mu   sync.Mutex
	seen bytes.Buffer
}

func openTerminal(t *testing.T, width, height uint16) (*terminal, *os.File) {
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
	program, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: height, Col: width}); err != nil {
		t.Fatal(err)
	}
	term := &terminal{main: main}
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := main.Read(buf)
			term.mu.Lock()
			term.seen.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { _ = main.Close() })
	return term, program
}

func (t *terminal) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.seen.String()
}

func (t *terminal) waitFor(test *testing.T, part string) {
	test.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(t.text(), part) {
			return
		}
	}
	test.Fatalf("%q was never shown; seen: %q", part, t.text())
}

func startLive(t *testing.T, width, height uint16) (*terminal, *exec.Cmd) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "dot-top")
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	term, program := openTerminal(t, width, height)
	cmd := exec.Command(bin)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = program, program, program
	cmd.Env = append(os.Environ(), "XDG_STATE_HOME="+t.TempDir(), "NO_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	_ = program.Close()
	return term, cmd
}

func TestLiveShowsTheMachineAndGivesTheTerminalBack(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	term, cmd := startLive(t, 100, 30)
	term.waitFor(t, "processes ")
	term.waitFor(t, "\x1b[?1049h")
	// A window that becomes smaller is drawn anew, for its new size.
	if err := unix.IoctlSetWinsize(int(term.main.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 12, Col: 40}); err != nil {
		t.Fatal(err)
	}
	term.waitFor(t, "\x1b[12;1H\x1b[2Kq quit  / find  s sort  ? keys")
	if _, err := term.main.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("q: %v", err)
	}
	term.waitFor(t, "\x1b[?25h\x1b[?1049l")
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

// TestBudget runs only when asked for, since other work on the computer
// would be measured too: DOT_TOP_BUDGET=1 (make budget, and CI).
func TestBudget(t *testing.T) {
	if os.Getenv("DOT_TOP_BUDGET") == "" {
		t.Skip("DOT_TOP_BUDGET is not set")
	}
	there, err := filepath.Glob("/proc/[0-9]*")
	if err != nil {
		t.Fatal(err)
	}
	for i := len(there); i < 600; i++ {
		c := exec.Command("sleep", "120")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	}
	term, cmd := startLive(t, 200, 60)
	term.waitFor(t, "processes ")
	began := time.Now()
	before := usedBy(t, cmd.Process.Pid)
	time.Sleep(30 * time.Second)
	cpu := 100 * (usedBy(t, cmd.Process.Pid) - before).Seconds() / time.Since(began).Seconds()
	peak := peakOf(t, cmd.Process.Pid)
	if _, err := term.main.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%.2f%% of a core, %.1f MiB, %d processes", cpu, float64(peak)/1024, max(len(there), 600))
	if cpu > budgetCPU {
		t.Errorf("%.2f%% of a core, the budget is %.0f%%", cpu, budgetCPU)
	}
	if peak > budgetMemory {
		t.Errorf("%d KiB, the budget is %d", peak, budgetMemory)
	}
}

// peakOf is the most memory that a process itself had, in KiB. What wait
// tells is no answer: that is the most of any program it ever started, and
// dot, which is asked every five minutes what was spent, is larger.
func peakOf(t *testing.T, pid int) int64 {
	t.Helper()
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(status), "VmHWM:")
	var kib int64
	if _, err := fmt.Sscan(after, &kib); err != nil {
		t.Fatal(err)
	}
	return kib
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
