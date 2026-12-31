// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package mac

import (
	"context"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// These tests compare with the system's own tools: a wrong field of a
// structure gives a number too, only not theirs.

func collected(t *testing.T, c collect.Collector) collect.Sample {
	t.Helper()
	var s collect.Sample
	if err := c.Collect(context.Background(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func value(t *testing.T, s collect.Sample, name string) float64 {
	t.Helper()
	v, ok := s.Value(name)
	if !ok {
		t.Fatalf("%s was not measured: %v", name, s.Metrics)
	}
	return v
}

func output(t *testing.T, name string, args ...string) string {
	t.Helper()
	b, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(b)
}

func near(t *testing.T, what string, got, want, by float64) {
	t.Helper()
	if math.Abs(got-want) > by {
		t.Errorf("%s = %v, the system's tool says %v", what, got, want)
	}
}

func TestCPUWhileOneCoreIsBusy(t *testing.T) {
	c := new(CPU)
	if s := collected(t, c); len(s.Metrics) != 1 {
		t.Errorf("one reading gave %v", s.Metrics)
	}
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
	}
	s := collected(t, c)
	cores, err := strconv.ParseFloat(strings.TrimSpace(output(t, "sysctl", "-n", "hw.logicalcpu")), 64)
	if err != nil {
		t.Fatal(err)
	}
	if busy := value(t, s, "cpu.total"); busy < 60/cores || busy > 100.1 {
		t.Errorf("%v%% busy with one of %v cores busy", busy, cores)
	}
	checkCores(t, s, cores)
	load, err := strconv.ParseFloat(strings.Fields(output(t, "sysctl", "-n", "vm.loadavg"))[1], 64)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "load.1", value(t, s, "load.1"), load, 1)
}

// checkCores holds the cores against their number and against the whole.
func checkCores(t *testing.T, s collect.Sample, cores float64) {
	t.Helper()
	var n, sum, most float64
	for _, m := range s.Metrics {
		if strings.HasPrefix(m.Name, "cpu.core.") {
			n, sum, most = n+1, sum+m.Value, max(most, m.Value)
		}
	}
	if n != cores || most < 40 {
		t.Errorf("%v cores of %v, the busiest %v%%", n, cores, most)
	}
	near(t, "the mean of the cores", sum/cores, value(t, s, "cpu.total"), 15)
}

func TestMemoryIsWhatVMStatSays(t *testing.T) {
	text := output(t, "vm_stat")
	page := func(name string) float64 {
		m := regexp.MustCompile(regexp.QuoteMeta(name) + `:\s+(\d+)`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("%s is not in %s", name, text)
		}
		n, _ := strconv.ParseFloat(m[1], 64)
		return n * float64(os.Getpagesize())
	}
	want := page("Anonymous pages") + page("Pages wired down") + page("Pages occupied by compressor") - page("Pages purgeable")
	s := collected(t, new(Memory))
	total := value(t, s, "mem.total")
	near(t, "mem.used", value(t, s, "mem.used"), want, total/20)
	size, _ := strconv.ParseFloat(strings.TrimSpace(output(t, "sysctl", "-n", "hw.memsize")), 64)
	near(t, "mem.total", total, size, 0)
	if used, all := value(t, s, "swap.used"), value(t, s, "swap.total"); used > all {
		t.Errorf("swap: %v of %v", used, all)
	}
}

func TestNetworkIsWhatNetstatSays(t *testing.T) {
	var down, up float64
	for line := range strings.Lines(output(t, "netstat", "-ibn")) {
		f := strings.Fields(line)
		if len(f) >= 10 && strings.HasPrefix(f[0], "en") && strings.HasPrefix(f[2], "<Link") {
			n := len(f)
			in, _ := strconv.ParseFloat(f[n-5], 64)
			out, _ := strconv.ParseFloat(f[n-2], 64)
			down, up = down+in, up+out
		}
	}
	in, out, err := bytesMoved()
	if err != nil {
		t.Fatal(err)
	}
	near(t, "bytes in", float64(in), down, 8<<20)
	near(t, "bytes out", float64(out), up, 8<<20)
	if in == 0 {
		t.Error("nothing ever came in")
	}
}

func TestDiskSeesAWrite(t *testing.T) {
	d := new(Disk)
	before := collected(t, d)
	f, err := os.Create(t.TempDir() + "/data")
	if err != nil {
		t.Fatal(err)
	}
	const size = 64 << 20
	if _, err := f.Write(make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	s := collected(t, d)
	if written := value(t, s, "disk.write") * s.Time.Sub(before.Time).Seconds(); written < size/2 {
		t.Errorf("%v bytes written, it were %v", written, size)
	}
}

// sleeper runs in /usr until the test ends.
func sleeper(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	cmd.Dir = "/usr"
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

// twice reads all processes before and after a second of work.
func twice(t *testing.T) map[int]collect.Process {
	t.Helper()
	c := &Processes{Folders: map[string]bool{"sleep": true}}
	collected(t, c)
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
	}
	byPID := map[int]collect.Process{}
	for _, p := range collected(t, c).Processes {
		byPID[p.PID] = p
	}
	return byPID
}

// ioreg prints the same registry. A virtual Mac has a card that tells nothing.
func TestGraphicsIsWhatIoregSays(t *testing.T) {
	tells := strings.Contains(output(t, "ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator"), `"Device Utilization %"=`)
	g := new(Graphics)
	if got := g.Caps()[0]; got.Supported != tells || (got.Reason == "") != tells {
		t.Errorf("ioreg tells it: %v; %+v", tells, got)
	}
	var s collect.Sample
	err := g.Collect(context.Background(), &s)
	if (err == nil) != tells {
		t.Errorf("ioreg tells it: %v; %v", tells, err)
	}
	if busy, ok := s.Value("gpu.busy"); ok != tells || busy < 0 || busy > 100 {
		t.Errorf("ioreg tells it: %v; %v%%, %v", tells, busy, ok)
	}
	t.Logf("%v", s.Metrics)
}

func TestProcessesAreWhatPSSays(t *testing.T) {
	pid := sleeper(t)
	byPID := twice(t)
	near(t, "the number of processes", float64(len(byPID)), float64(strings.Count(output(t, "ps", "-axo", "pid="), "\n")), 25)
	if me := byPID[os.Getpid()]; me.CPU < 50 || me.CPU > 400 || me.PPID != os.Getppid() {
		t.Errorf("this busy test is %+v", me)
	}
	child := byPID[pid]
	kib, err := strconv.ParseFloat(strings.TrimSpace(output(t, "ps", "-o", "rss=", "-p", strconv.Itoa(pid))), 64)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "memory of sleep", float64(child.RSS), kib*1024, 1<<20)
	child.RSS, child.CPU = 0, 0
	if want := (collect.Process{PID: pid, PPID: os.Getpid(), Start: child.Start, Name: "sleep", Folder: "/usr", State: 'S'}); child != want {
		t.Errorf("sleep is %+v, want %+v", child, want)
	}
}

func TestDetail(t *testing.T) {
	pid := sleeper(t)
	start, err := StartOf(pid)
	if err != nil {
		t.Fatal(err)
	}
	// Until it has become sleep, the new process is still this test.
	time.Sleep(200 * time.Millisecond)
	d, ok := DetailOf(pid, start)
	if want := (Detail{Command: "sleep 30", Folder: "/usr", User: strconv.Itoa(os.Getuid()), Threads: 1}); !ok || d != want {
		t.Errorf("%+v (%v), want %+v", d, ok, want)
	}
	if _, ok := DetailOf(pid, start+1); ok {
		t.Error("another process's detail was given")
	}
}

func TestArgumentsLeaveTheEnvironmentOut(t *testing.T) {
	b := []byte("\x02\x00\x00\x00/bin/x\x00\x00\x00x\x00a b\x00SECRET=1\x00")
	if got := arguments(b); got != "x a b" {
		t.Errorf("%q", got)
	}
	for _, b := range []string{"", "\x01", "\xff\xff\xff\x7f/bin/x"} {
		if got := arguments([]byte(b)); got != "" {
			t.Errorf("%q gave %q", b, got)
		}
	}
}
