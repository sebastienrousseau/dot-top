// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// folder writes files, by their path under a new folder, and returns it.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, files)
	return root
}

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func collected(t *testing.T, c collect.Collector) collect.Sample {
	t.Helper()
	var s collect.Sample
	if err := c.Collect(context.Background(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func want(t *testing.T, s collect.Sample, name string, v float64) {
	t.Helper()
	got, ok := s.Value(name)
	if !ok || math.Abs(got-v) > 1e-6*math.Max(1, v) {
		t.Errorf("%s = %v (measured: %v), want %v", name, got, ok, v)
	}
}

func TestCPUNeedsTwoReadings(t *testing.T) {
	root := folder(t, map[string]string{
		"stat":    "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 100 0 100 800 0 0 0 0 0 0\nintr 5\n",
		"loadavg": "1.25 0.5 0.1 1/2 3\n",
	})
	c := &CPU{Root: root}
	s := collected(t, c)
	if _, ok := s.Value("cpu.total"); ok {
		t.Error("one reading gave a rate")
	}
	want(t, s, "load.1", 1.25)
	// 100 ticks more: 20 user, 5 steal, 70 idle and 5 waiting for a disk.
	put(t, root, map[string]string{"stat": "cpu  120 0 100 870 5 0 0 5 9 0\ncpu0 200 0 100 800 0 0 0 0 0 0\nintr 5\n"})
	s = collected(t, c)
	want(t, s, "cpu.total", 25)
	want(t, s, "cpu.core.0", 100)
	// Counters that went back measure nothing.
	put(t, root, map[string]string{"stat": "cpu  1 0 1 8 0 0 0 0 0 0\nintr 5\n"})
	if _, ok := collectedValue(t, c, "cpu.total"); ok {
		t.Error("a counter that went back gave a rate")
	}
}

func collectedValue(t *testing.T, c collect.Collector, name string) (float64, bool) {
	t.Helper()
	s := collected(t, c)
	return s.Value(name)
}

func TestMemoryIsWhatProgramsCannotGet(t *testing.T) {
	root := folder(t, map[string]string{"meminfo": "MemTotal: 1000 kB\nMemFree: 10 kB\nMemAvailable: 600 kB\nSwapTotal: 50 kB\nSwapFree: 20 kB\n"})
	s := collected(t, &Memory{Root: root})
	want(t, s, "mem.total", 1000*1024)
	want(t, s, "mem.used", 400*1024)
	want(t, s, "swap.used", 30*1024)
	put(t, root, map[string]string{"meminfo": "MemTotal: 1000 kB\nMemFree: 10 kB\n"})
	if err := (&Memory{Root: root}).Collect(context.Background(), &s); err == nil {
		t.Error("a file without MemAvailable gave no error")
	}
}

func TestNetworkCountsEachByteOnce(t *testing.T) {
	const head = "Inter-| Receive\n face |bytes\n"
	row := func(down, up string) string { return down + " 0 0 0 0 0 0 0 " + up + " 0 0 0 0 0 0 0\n" }
	root := folder(t, map[string]string{"net/dev": head + "    lo: " + row("5", "5") + "  eth0: " + row("1000", "10") + "docker0: " + row("1000", "10")})
	c := &Network{Root: root}
	first := collected(t, c)
	if len(first.Metrics) != 0 {
		t.Errorf("one reading gave %v", first.Metrics)
	}
	at := first.Time
	put(t, root, map[string]string{"net/dev": head + "    lo: " + row("900", "900") + "  eth0: " + row("3000", "510") + "docker0: " + row("3000", "510")})
	s := collected(t, c)
	seconds := s.Time.Sub(at).Seconds()
	want(t, s, "net.down", 2000/seconds)
	want(t, s, "net.up", 500/seconds)
}

func TestDiskLeavesOutWhatIsOnTopOfAnother(t *testing.T) {
	sys := folder(t, map[string]string{"nvme0n1/x": "", "zram0/x": "", "dm-0/x": ""})
	stats := func(read, written string) string {
		var all strings.Builder
		for _, n := range []string{"nvme0n1", "nvme0n1p1", "zram0", "dm-0"} {
			all.WriteString(" 259 0 " + n + " 1 1 " + read + " 1 1 1 " + written + " 1 0 1 1\n")
		}
		return all.String()
	}
	root := folder(t, map[string]string{"diskstats": stats("10", "20")})
	c := &Disk{Root: root, Sys: sys}
	first := collected(t, c)
	at := first.Time
	put(t, root, map[string]string{"diskstats": stats("12", "23")})
	s := collected(t, c)
	seconds := s.Time.Sub(at).Seconds()
	want(t, s, "disk.read", 2*512/seconds)
	want(t, s, "disk.write", 3*512/seconds)
}

// stat is a line of proc_pid_stat(5) with what dot-top reads.
func stat(pid, name, used, start, pages string) string {
	return pid + " (" + name + ") S 1 1 1 0 -1 0 0 0 0 0 " + used + " 0 0 0 20 0 1 0 " + start + " 999 " + pages + " 0\n"
}

func TestProcessesAreKnownByTheirStartToo(t *testing.T) {
	root := folder(t, map[string]string{
		"10/stat": stat("10", "a) b (c", "100", "7", "3"), "11/stat": stat("11", "old", "500", "8", "1"),
		"12/stat": "no process", "self/stat": stat("9", "x", "0", "1", "1"),
	})
	c := &Processes{Root: root, PageSize: 4096, Hz: 100}
	s := collected(t, c)
	if len(s.Processes) != 2 {
		t.Fatalf("processes: %+v", s.Processes)
	}
	first := byPID(s)
	if !math.IsNaN(first[10].CPU) || !math.IsNaN(first[11].CPU) {
		t.Errorf("a rate after one reading: %+v", first)
	}
	got := first[10]
	got.CPU = 0
	if want := (collect.Process{PID: 10, PPID: 1, Start: 7, Name: "a) b (c", State: 'S', RSS: 3 * 4096}); got != want {
		t.Errorf("read as %+v, want %+v", got, want)
	}
	at := c.at
	// 10 used 50 ticks; PID 11 is another process now.
	put(t, root, map[string]string{"10/stat": stat("10", "a", "150", "7", "3"), "11/stat": stat("11", "new", "900", "99", "1")})
	s = collected(t, c)
	if cpu := byPID(s)[11].CPU; !math.IsNaN(cpu) {
		t.Errorf("a PID that was used again got a rate: %v", cpu)
	}
	if cpu, wanted := byPID(s)[10].CPU, 50/s.Time.Sub(at).Seconds(); math.Abs(cpu-wanted) > 1e-6*wanted {
		t.Errorf("cpu = %v, want %v", cpu, wanted)
	}
}

func byPID(s collect.Sample) map[int]collect.Process {
	all := make(map[int]collect.Process, len(s.Processes))
	for _, p := range s.Processes {
		all[p.PID] = p
	}
	return all
}

func TestNothingToReadIsAnError(t *testing.T) {
	none := filepath.Join(t.TempDir(), "none")
	for _, c := range []collect.Collector{&CPU{Root: none}, &Memory{Root: none}, &Network{Root: none}, &Disk{Root: none, Sys: none}, &Processes{Root: none}} {
		var s collect.Sample
		if err := c.Collect(context.Background(), &s); err == nil {
			t.Errorf("%s: no error", c.Name())
		}
		if len(c.Caps()) == 0 || c.Interval() <= 0 {
			t.Errorf("%s says nothing about itself", c.Name())
		}
	}
}

func TestDetail(t *testing.T) {
	root := folder(t, map[string]string{
		"10/stat": stat("10", "a", "1", "7", "3"), "10/cmdline": "a\x00--b\x00c d\x00",
		"10/status": "Name:\ta\nUid:\t1000\t1000\nThreads:\t4\n",
	})
	if err := os.Symlink("/work", filepath.Join(root, "10/cwd")); err != nil {
		t.Fatal(err)
	}
	got, ok := DetailOf(root, 10, 7)
	if want := (Detail{Command: "a --b c d", Folder: "/work", User: "1000", Threads: 4}); !ok || got != want {
		t.Errorf("%+v (%v), want %+v", got, ok, want)
	}
	if _, ok := DetailOf(root, 10, 8); ok {
		t.Error("another process's detail was given")
	}
	if _, ok := DetailOf(root, 11, 7); ok {
		t.Error("detail of a process that is not there")
	}
	c := &Processes{Root: root, PageSize: 1, Hz: 100, Folders: map[string]bool{"a": true}}
	if s := collected(t, c); s.Processes[0].Folder != "/work" {
		t.Errorf("folder %q", s.Processes[0].Folder)
	}
}

func FuzzParseStat(f *testing.F) {
	f.Add([]byte(stat("10", "a) b (c", "100", "7", "3")))
	f.Add([]byte("1 (x"))
	f.Add([]byte(")("))
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, _, ok := parseStat(b); ok && (p.PID < 0 || p.State == 0) {
			t.Errorf("%q gave %+v", b, p)
		}
	})
}
