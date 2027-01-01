// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func filled() *Model {
	m := New(false)
	metrics := map[string][]collect.Metric{
		"cpu":  {{Name: "cpu.total", Value: 42}},
		"mem":  {{Name: "mem.total", Value: 16 << 30}, {Name: "mem.used", Value: 4 << 30}},
		"disk": {{Name: "disk.read", Value: 2048}, {Name: "disk.write", Value: 0}},
		"net":  {{Name: "net.down", Value: 5 << 20}, {Name: "net.up", Value: 10}},
	}
	for name, v := range metrics {
		m.Take(collect.Result{Collector: name, Sample: collect.Sample{Time: noon, Metrics: v}})
	}
	m.Take(processes(
		collect.Process{PID: 1, Start: 1, Name: "init", State: 'S', CPU: 0, RSS: 9 << 20},
		collect.Process{PID: 20, Start: 2, Name: "busy", State: 'R', CPU: 88.5, RSS: 1 << 20},
		collect.Process{PID: 30, Start: 3, Name: "new\x1b[31m世", State: 'R', CPU: math.NaN(), RSS: 99 << 20},
	))
	m.SetAgents([]Agent{{Tool: "claude", State: "blocked", Folder: "~/dotfiles", Since: noon.Add(-3 * time.Minute)}, {Tool: "codex", State: "idle", Folder: "~/x", Since: noon}})
	return m
}

func processes(p ...collect.Process) collect.Result {
	return collect.Result{Collector: "proc", Sample: collect.Sample{Time: noon, Processes: p}}
}

func shown(m *Model) string { return strings.Join(m.View(), "\n") }

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%q is not in:\n%s", p, text)
		}
	}
}

// A window of any size is filled and never left: no line is wider than it,
// and none is under its last row.
func TestEverySizeFits(t *testing.T) {
	for _, colour := range []bool{false, true} {
		m := filled()
		m.Colour = colour
		for w := 1; w <= 240; w += 7 {
			for h := 1; h <= 70; h += 3 {
				checkFits(t, m, w, h)
			}
		}
	}
}

func checkFits(t *testing.T, m *Model, w, h int) {
	t.Helper()
	m.Resize(w, h)
	lines := m.View()
	if len(lines) != h {
		t.Fatalf("%dx%d: %d lines", w, h, len(lines))
	}
	for _, l := range lines {
		if visible(l) > w {
			t.Fatalf("%dx%d: %d columns in %q", w, h, visible(l), l)
		}
	}
}

func TestAQuarterWindowHasTheEssentials(t *testing.T) {
	m := filled()
	m.Resize(45, 20)
	has(t, shown(m), "cpu     42%", "mem    4.0G", "read   2.0K", "down   5.0M", "agents 2", "blocked", "~/dotfiles", "busy", "q quit")
}

func TestAWideWindowHasTheProcessesBeside(t *testing.T) {
	m := filled()
	m.Resize(160, 40)
	first := m.View()[0]
	has(t, first, "cpu     42%", "processes 3 by cpu")
}

func TestWhatWasNotMeasuredIsNoNumber(t *testing.T) {
	m := New(false)
	has(t, shown(m), "cpu  n/a, first reading", "mem  n/a")
	m.Take(collect.Result{Collector: "cpu", Err: errors.New("no\x1b /proc")})
	has(t, shown(m), "cpu  n/a: no? /proc")
	has(t, shown(filled()), "  n/a    99M")
}

func TestNoControlCharacterOfAProcessGetsOut(t *testing.T) {
	text := shown(filled())
	if strings.Contains(text, "\x1b") {
		t.Errorf("an escape is in:\n%s", text)
	}
	has(t, text, "new?[31m?")
}

func TestAlertsAreFirstAndFit(t *testing.T) {
	m := filled()
	m.SetAlerts([]string{"claude dotfiles waits for you, 3m", "memory 97% full, 2m"})
	m.Resize(40, 12)
	if v := m.View(); v[0] != "! claude dotfiles waits for you, 3m +1" || len(v) != 12 {
		t.Errorf("%d lines, the first: %q", len(v), v[0])
	}
	m.Resize(20, 4)
	if v := m.View(); v[0] != "! claude dotfiles +1" {
		t.Errorf("the count is kept in a small window: %q", v[0])
	}
	m.SetAlerts([]string{"\x1b[2Jname"})
	has(t, shown(m), "! ?[2Jname")
	m.SetAlerts(nil)
	if v := m.View(); strings.Contains(v[0], "!") {
		t.Errorf("without alerts: %q", v[0])
	}
}

func order(m *Model) string {
	names := make([]string, 0, len(m.shown))
	for _, p := range m.shown {
		names = append(names, p.Name[:3])
	}
	return strings.Join(names, " ")
}

func TestTheOrder(t *testing.T) {
	m := filled()
	for _, want := range []string{"cpu: bus ini new", "memory: new ini bus", "name: bus ini new", "cpu: bus ini new"} {
		if got := m.order.String() + ": " + order(m); got != want {
			t.Errorf("%s, want %s", got, want)
		}
		m.Key("s")
	}
}

func TestKeys(t *testing.T) {
	m := filled()
	for _, k := range []string{"/", "I", "n", "q", "backspace", "enter"} {
		if !m.Key(k) {
			t.Fatalf("%s ended it while a name is typed", k)
		}
	}
	if got := order(m); got != "ini" {
		t.Errorf("filtered: %s", got)
	}
	m.Key("esc")
	if got := order(m); got != "bus ini new" {
		t.Errorf("after esc: %s", got)
	}
	m.Key("1")
	if strings.Contains(shown(m), "42%") {
		t.Error("1 did not hide the processor")
	}
	m.Key("?")
	has(t, shown(m), "select a process")
	if m.Key("q") || m.Key("ctrl+c") {
		t.Error("q did not end it")
	}
}

func TestPausedKeepsEverything(t *testing.T) {
	m := filled()
	m.Key("space")
	m.Take(processes())
	m.SetAgents(nil)
	has(t, shown(m), "PAUSED", "busy", "agents 2")
	m.Key("space")
	m.Take(processes())
	if strings.Contains(shown(m), "busy") {
		t.Error("it stayed paused")
	}
}

// The list is sorted again every other second: the selection stays on the
// process, not on the row.
func TestTheSelectionFollowsItsProcess(t *testing.T) {
	m := filled()
	m.Key("down")
	m.Key("k")
	m.Key("j")
	if got := m.shown[m.selected].Name; got != "init" {
		t.Fatalf("selected %s", got)
	}
	m.Take(processes(
		collect.Process{PID: 20, Start: 2, Name: "busy", CPU: 5, RSS: 1}, collect.Process{PID: 40, Start: 4, Name: "more", CPU: 9, RSS: 1},
		collect.Process{PID: 1, Start: 1, Name: "init", CPU: 1, RSS: 1}))
	if got := m.shown[m.selected].Name; got != "init" {
		t.Errorf("then selected %s", got)
	}
	m.Key("end")
	m.Key("pgdown")
	m.Take(processes())
	if m.selected != 0 {
		t.Errorf("row %d of none is selected", m.selected)
	}
}

func TestBytes(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 999: "999", 1000: "1.0K", 10 << 20: "10M", 3.4 * (1 << 30): "3.4G", 1023 * (1 << 30): "1.0T"} {
		if got := bytesOf(v); got != want {
			t.Errorf("%v = %q, want %q", v, got, want)
		}
	}
	for d, want := range map[time.Duration]string{time.Second: "now", time.Hour: "1h", 49 * time.Hour: "2d"} {
		if got := age(d); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
}

func BenchmarkFrame(b *testing.B) {
	m := New(true)
	all := make([]collect.Process, 0, 600)
	for i := range 600 {
		all = append(all, collect.Process{PID: i + 1, Start: uint64(i), Name: "process", State: 'S', CPU: float64(i % 7), RSS: uint64(i) << 20})
	}
	m.Resize(200, 60)
	r := collect.Result{Collector: "cpu", Sample: collect.Sample{Time: noon, Metrics: []collect.Metric{{Name: "cpu.total", Value: 42}}}}
	for b.Loop() {
		m.Take(processes(all...))
		m.Take(r)
		m.View()
	}
}
