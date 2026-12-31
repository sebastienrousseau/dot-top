//go:build linux || darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func sleeper(t *testing.T) (*exec.Cmd, Target) {
	t.Helper()
	c := exec.Command("sleep", "60")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	start, err := startOf(c.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return c, Target{PID: c.Process.Pid, Start: start}
}

// ps asks the system's own ps for a field of a process.
func ps(t *testing.T, pid int, field string) string {
	t.Helper()
	b, err := exec.Command("ps", "-o", field+"=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func waitState(t *testing.T, pid int, want string) {
	t.Helper()
	for range 200 {
		if ps(t, pid, "state")[:1] == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state %s, want %s", ps(t, pid, "state"), want)
}

// The same number, another start: that is another process, and it lives on.
func TestAPIDThatWasUsedAgainIsLeftAlone(t *testing.T) {
	c, target := sleeper(t)
	target.Start--
	for _, a := range []Action{End, Force, Suspend, Resume, Slow} {
		if err := Do(target, a); !errors.Is(err, ErrGone) {
			t.Errorf("action %d: %v", a, err)
		}
	}
	waitState(t, c.Process.Pid, "S")
	if nice := ps(t, c.Process.Pid, "nice"); nice == strconv.Itoa(slow) {
		t.Error("it was slowed")
	}
}

func TestSuspendResumeSlow(t *testing.T) {
	c, target := sleeper(t)
	for _, step := range []struct {
		action Action
		state  string
	}{{Suspend, "T"}, {Resume, "S"}} {
		if err := Do(target, step.action); err != nil {
			t.Fatal(err)
		}
		waitState(t, c.Process.Pid, step.state)
	}
	if err := Do(target, Slow); err != nil {
		t.Fatal(err)
	}
	if nice := ps(t, c.Process.Pid, "nice"); nice != "10" {
		t.Errorf("nice %s", nice)
	}
}

func TestEndAndForce(t *testing.T) {
	for action, want := range map[Action]syscall.Signal{End: syscall.SIGTERM, Force: syscall.SIGKILL} {
		c, target := sleeper(t)
		if err := Do(target, action); err != nil {
			t.Fatal(err)
		}
		_ = c.Wait()
		if got := c.ProcessState.Sys().(syscall.WaitStatus).Signal(); got != want {
			t.Errorf("ended by %v, want %v", got, want)
		}
		if err := Do(target, action); !errors.Is(err, ErrGone) {
			t.Errorf("once more: %v", err)
		}
	}
}

func TestProtected(t *testing.T) {
	for _, pid := range []int{-1, 0, 1, os.Getpid()} {
		if err := Do(Target{PID: pid}, End); !errors.Is(err, ErrProtected) {
			t.Errorf("%d: %v", pid, err)
		}
	}
	_, target := sleeper(t)
	if err := Do(target, 0); err == nil {
		t.Error("an unknown action did something")
	}
}
