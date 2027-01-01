// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

//go:build linux || darwin

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A reading of a program that has been running for a while.
type reading struct {
	memory int64 // KiB
	files  int
}

// room is what the middle of the last quarter may be above that of the
// second one, in KiB. The first quarter is left out: a program that starts
// grows.
const room = 2 << 10

// warm is the size, in KiB, that both programs reach before Go first frees
// what they no longer use, and keep: 9500 after hours. The recorder does so
// little that a slow computer takes over a minute to get there. Growth that
// ends below it says nothing yet; a leak goes past it, in the long run at least.
const warm = 12 << 10

// grew says what became more from the second quarter of a run to its last.
func grew(all []reading) error {
	quarter := len(all) / 4
	if quarter == 0 {
		return errors.New("too few readings")
	}
	middle := func(from int, of func(reading) int64) int64 {
		values := make([]int64, 0, quarter)
		for _, r := range all[from : from+quarter] {
			values = append(values, of(r))
		}
		slices.Sort(values)
		return values[quarter/2]
	}
	last := len(all) - quarter
	memory := func(r reading) int64 { return r.memory }
	files := func(r reading) int64 { return int64(r.files) }
	if a, b := middle(quarter, memory), middle(last, memory); b > max(a+room, warm) {
		return fmt.Errorf("the memory grew from %d to %d KiB", a, b)
	}
	if a, b := middle(quarter, files), middle(last, files); b > a+2 {
		return fmt.Errorf("the open files grew from %d to %d", a, b)
	}
	return nil
}

func TestGrewTellsALeakFromAProgramThatWarmsUp(t *testing.T) {
	run := func(of func(i int) reading) error {
		all := make([]reading, 0, 400)
		for i := range 400 {
			all = append(all, of(i))
		}
		return grew(all)
	}
	for name, c := range map[string]struct {
		of   func(int) reading
		fine bool
	}{
		"steady":           {func(i int) reading { return reading{15000 + int64(i%7)*100, 12 + i%2} }, true},
		"warms up":         {func(i int) reading { return reading{8000 + int64(min(i, 90))*80, 12} }, true},
		"warms up slowly":  {func(i int) reading { return reading{6872 + int64(min(max(i-150, 0), 100))*25, 12} }, true},
		"leaks when small": {func(i int) reading { return reading{6872 + int64(i)*20, 12} }, false},
		"one high reading": {func(i int) reading { return reading{15000 + int64(i/399)*90000, 12} }, true},
		"leaks memory":     {func(i int) reading { return reading{15000 + int64(i)*12, 12} }, false},
		"leaks files":      {func(i int) reading { return reading{15000, 12 + i/40} }, false},
	} {
		if err := run(c.of); (err == nil) != c.fine {
			t.Errorf("%s: %v", name, err)
		}
	}
	if grew(make([]reading, 3)) == nil {
		t.Error("three readings say nothing")
	}
}

// watched is a program that the soak looks at.
type watched struct {
	name string
	cmd  *exec.Cmd
	used time.Duration // at the start
	all  []reading
}

func (w *watched) look(t *testing.T) {
	t.Helper()
	now, _ := memoryOf(t, w.cmd.Process.Pid)
	w.all = append(w.all, reading{now, filesOf(t, w.cmd.Process.Pid)})
}

// judge says how the program did in a run of that length.
func (w *watched) judge(t *testing.T, long time.Duration) {
	t.Helper()
	pid := w.cmd.Process.Pid
	cpu := 100 * (usedBy(t, pid) - w.used).Seconds() / long.Seconds()
	now, peak := memoryOf(t, pid)
	t.Logf("%s after %v: %.2f%% of a core, %d KiB now, %d KiB at most, %d files", w.name, long, cpu, now, peak, filesOf(t, pid))
	if err := grew(w.all); err != nil {
		t.Errorf("%s: %v", w.name, err)
	}
	if long >= time.Hour && cpu > budgetCPU {
		t.Errorf("%s: %.2f%% of a core, the budget is %.0f%%", w.name, cpu, budgetCPU)
	}
}

// disturb types a key and gives the window another size.
func (t *terminal) disturb(test *testing.T, i int) {
	test.Helper()
	if _, err := t.main.WriteString([]string{"s", "t", "?", "\x1b", "a", "j", "a", "k"}[i%8]); err != nil {
		test.Fatal(err)
	}
	size := &unix.Winsize{Row: uint16(20 + i%5*10), Col: uint16(60 + i%6*30)} // #nosec G115 -- small
	if err := unix.IoctlSetWinsize(int(t.main.Fd()), unix.TIOCSWINSZ, size); err != nil {
		test.Fatal(err)
	}
}

// TestSoak lets the live view and the recorder run side by side for as long as
// DOT_TOP_SOAK says (make soak SOAK=24h), and types and resizes all the while.
// Neither may grow, take more than the budget, or stop.
func TestSoak(t *testing.T) {
	long, err := time.ParseDuration(os.Getenv("DOT_TOP_SOAK"))
	if err != nil {
		t.Skip("DOT_TOP_SOAK is not set")
	}
	term, view := startLive(t, 200, 60)
	term.waitFor(t, "processes ")
	state := t.TempDir()
	recorder := exec.Command(view.Path, "record", "start")
	recorder.Env = append(os.Environ(), "XDG_STATE_HOME="+state)
	if err := recorder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = recorder.Process.Kill() })

	both := []*watched{{name: "view", cmd: view}, {name: "recorder", cmd: recorder}}
	for _, w := range both {
		w.used = usedBy(t, w.cmd.Process.Pid)
	}
	began, step := time.Now(), max(long/1000, 250*time.Millisecond)
	for i := 0; time.Since(began) < long; i++ {
		term.disturb(t, i)
		time.Sleep(step)
		term.forget()
		for _, w := range both {
			w.look(t)
		}
	}
	for _, w := range both {
		w.judge(t, time.Since(began).Round(time.Second))
	}
	if size := sizeOf(t, state); size > 0 {
		t.Logf("%d bytes recorded", size)
	} else if long >= 30*time.Second {
		t.Error("nothing was recorded")
	}
	endBoth(t, term, view, recorder)
}

func endBoth(t *testing.T, term *terminal, view, recorder *exec.Cmd) {
	t.Helper()
	if _, err := term.main.WriteString("\x1b\x1bq"); err != nil {
		t.Fatal(err)
	}
	if err := view.Wait(); err != nil {
		t.Errorf("the view ended with %v", err)
	}
	if err := recorder.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Wait(); err != nil {
		t.Errorf("the recorder ended with %v", err)
	}
}

// sizeOf is how much there is in a folder, in bytes.
func sizeOf(t *testing.T, folder string) (size int64) {
	t.Helper()
	err := filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			size += info.Size()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return size
}
