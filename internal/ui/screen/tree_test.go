// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

func names(m *Model) string {
	out := make([]string, 0, len(m.shown))
	for i, p := range m.shown {
		out = append(out, strings.Repeat(">", m.depth[i])+p.Name)
	}
	return strings.Join(out, " ")
}

func TestTree(t *testing.T) {
	m := New(false)
	m.Take(processes(
		collect.Process{PID: 1, Name: "init"}, collect.Process{PID: 2, PPID: 1, Name: "shell", CPU: 1},
		collect.Process{PID: 3, PPID: 2, Name: "make", CPU: 9}, collect.Process{PID: 4, PPID: 1, Name: "web", CPU: 5},
		collect.Process{PID: 5, PPID: 99, Name: "lost", CPU: 2}))
	m.Key("t")
	if got := names(m); got != "lost init >web >shell >>make" {
		t.Errorf("tree: %s", got)
	}
	m.Key("t")
	if got := order(m); got != "mak web los she ini" {
		t.Errorf("list again: %s", got)
	}
}

// Numbers that were used again can make two processes each other's parent.
func TestARingOfParentsLosesNobody(t *testing.T) {
	m := New(false)
	m.Key("t")
	m.SetAgents([]Agent{{Tool: "claude", Path: "/x"}})
	m.Take(processes(
		collect.Process{PID: 2, PPID: 3, Name: "claude", Folder: "/x", RSS: 1}, collect.Process{PID: 3, PPID: 2, Name: "b"},
		collect.Process{PID: 7, PPID: 7, Name: "c"}))
	if len(m.shown) != 3 || len(m.depth) != 3 {
		t.Errorf("%d of 3 shown", len(m.shown))
	}
}

func TestTheMenuActsOnTheProcessItNamed(t *testing.T) {
	m := filled()
	m.Key("j")
	m.Key("x")
	has(t, shown(m), "init 1: y end")
	// The list changes while the menu is open: the target does not.
	m.Take(processes(collect.Process{PID: 50, Start: 9, Name: "other", CPU: 90}))
	has(t, shown(m), "init 1: y end")
	if _, ok := m.Wanted(); ok {
		t.Error("something was asked for before an answer")
	}
	m.Key("y")
	r, ok := m.Wanted()
	if !ok || r.Process.PID != 1 || r.Process.Start != 1 || r.Do != "end" {
		t.Errorf("asked for %+v", r)
	}
	if _, again := m.Wanted(); again {
		t.Error("asked for twice")
	}
}

func TestAnyOtherKeyClosesTheMenu(t *testing.T) {
	for _, k := range []string{"esc", "q", "enter", "x", "1"} {
		m := filled()
		m.Key("x")
		if !m.Key(k) {
			t.Errorf("%s ended dot-top", k)
		}
		if _, ok := m.Wanted(); ok || strings.Contains(shown(m), "y end") {
			t.Errorf("%s did something", k)
		}
	}
	m := New(false)
	m.Key("x")
	m.Key("y")
	m.Key("enter")
	if r, ok := m.Wanted(); ok {
		t.Errorf("with no process it asked for %+v", r)
	}
}

func TestAnOutcomeStaysUntilTheNextKey(t *testing.T) {
	m := filled()
	m.Tell("init 1: end: not\x1b allowed")
	has(t, shown(m), "init 1: end: not? allowed")
	m.Key("enter")
	r, _ := m.Wanted()
	if r.Do != "detail" || strings.Contains(shown(m), "not? allowed") {
		t.Errorf("asked for %+v", r)
	}
	m.ShowDetail([]string{"busy", "command \x1b[2J" + strings.Repeat("x", 500)})
	for _, size := range [][2]int{{20, 1}, {45, 20}, {200, 60}} {
		checkFits(t, m, size[0], size[1])
	}
	has(t, shown(m), "command ?[2Jxxx")
	m.Key("esc")
	if strings.Contains(shown(m), "command") {
		t.Error("the detail stayed")
	}
}

// Two folders with the same start must not look the same.
func TestAFolderKeepsItsEnd(t *testing.T) {
	for _, c := range []struct {
		width int
		want  string
	}{{40, "~/work/repos/shell/dotfiles"}, {20, "…/shell/dotfiles"}, {12, "…/dotfiles"}, {6, "…files"}, {1, "~/work/repos/shell/dotfiles"}} {
		if got := tail("~/work/repos/shell/dotfiles", c.width); got != c.want {
			t.Errorf("%d: %q, want %q", c.width, got, c.want)
		}
	}
}

func TestAnAgentIsChargedForAllItStarted(t *testing.T) {
	m := New(false)
	m.Resize(100, 30)
	m.SetAgents([]Agent{
		{Tool: "claude", State: "running", Path: "/a", Folder: "~/a"},
		{Tool: "codex", State: "idle", Path: "/b", Folder: "~/b"},
	})
	list := []collect.Process{
		{PID: 10, PPID: 1, Name: "claude", Folder: "/a", CPU: 10, RSS: 100 << 20},
		{PID: 11, PPID: 10, Name: "claude", Folder: "/a", CPU: 1, RSS: 10 << 20},
		{PID: 12, PPID: 11, Name: "go", CPU: 50, RSS: 90 << 20},
		{PID: 20, PPID: 1, Name: "codex", Folder: "/b", CPU: 1, RSS: 1 << 20},
		{PID: 21, PPID: 1, Name: "codex", Folder: "/b", CPU: 1, RSS: 1 << 20},
	}
	m.Take(processes(list...))
	has(t, shown(m), " 61.0   200M claude   ~/a", "n/a    n/a codex    ~/b")
}

func TestOnlyTheAgents(t *testing.T) {
	m := filled()
	m.SetAgents([]Agent{
		{Tool: "claude", State: "running", Folder: "~/a", Cache: &Cache{Context: 222433, Hit: 96.4, Miss: "compacted", MissAt: noon.Add(-12 * time.Minute)}},
		{Tool: "codex", State: "idle", Folder: "~/b"},
	})
	m.Resize(70, 20)
	m.Key("a")
	text := shown(m)
	has(t, text, "222K tokens, 96% cached, missed 12m ago: compacted", "tokens n/a")
	m.Resize(45, 20)
	has(t, shown(m), "222K tokens, 96% cached, compacted 12m ago")
	if strings.Contains(text, "cpu") || strings.Contains(text, "processes") {
		t.Errorf("more than the agents:\n%s", text)
	}
	for w := 1; w < 100; w += 9 {
		for h := 1; h < 9; h++ {
			checkFits(t, m, w, h)
		}
	}
	m.Resize(70, 20)
	m.Key("a")
	has(t, shown(m), "cpu", "processes")
	for n, want := range map[int]string{7: "7", 1499: "1K", 999499: "999K", 999500: "1.0M"} {
		if got := count(n); got != want {
			t.Errorf("%d is %q, want %q", n, got, want)
		}
	}
}

func TestTheHardwareLine(t *testing.T) {
	m := filled()
	if m.hardware(80) != nil {
		t.Error("a line about nothing")
	}
	m.Take(collect.Result{Collector: "hw", Sample: collect.Sample{Time: noon, Metrics: []collect.Metric{
		{Name: "temp.cpu", Value: 61.5}, {Name: "gpu.busy", Value: 12}, {Name: "gpu.power", Value: 18}, {Name: "wait.cpu", Value: 0.9}, {Name: "wait.memory", Value: 30},
	}}})
	for width, want := range map[int]string{
		80: "cpu 62°  gpu 12% 18W  waits cpu 1%  mem 30%", 20: "cpu 62°  gpu 12% 18W", 10: "cpu 62°",
	} {
		if got := strings.Join(m.hardware(width), "|"); got != want {
			t.Errorf("%d: %q, want %q", width, got, want)
		}
	}
	m.Colour = true
	has(t, m.hardware(80)[0], " \x1b[1;31mmem 30%\x1b[0m")
	m.Key("7")
	if strings.Contains(shown(m), "waits") {
		t.Error("7 did not hide it")
	}
}
