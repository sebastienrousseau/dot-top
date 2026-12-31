// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

//go:build linux || darwin

package main

import (
	"bytes"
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
	main, program := openPair(t)
	if err := unix.IoctlSetWinsize(int(main.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: height, Col: width}); err != nil {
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

func (t *terminal) forget() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seen.Reset()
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

// TestBudget runs only when asked for, since other work on the computer
// would be measured too: DOT_TOP_BUDGET=1 (make budget, and CI).
func TestBudget(t *testing.T) {
	if os.Getenv("DOT_TOP_BUDGET") == "" {
		t.Skip("DOT_TOP_BUDGET is not set")
	}
	there := processes(t)
	for i := there; i < 600; i++ {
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
	_, peak := memoryOf(t, cmd.Process.Pid)
	if _, err := term.main.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%.2f%% of a core, %.1f MiB, %d processes", cpu, float64(peak)/1024, max(there, 600))
	if cpu > budgetCPU {
		t.Errorf("%.2f%% of a core, the budget is %.0f%%", cpu, budgetCPU)
	}
	if peak > budgetMemory {
		t.Errorf("%d KiB, the budget is %d", peak, budgetMemory)
	}
}
