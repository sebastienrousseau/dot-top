// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package alert

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

var start = time.Unix(1_800_000_000, 0)

func texts(alerts []Alert) string {
	out := make([]string, len(alerts))
	for i, a := range alerts {
		out[i] = a.Text
	}
	return strings.Join(out, "|")
}

func looks(w *Watch, seconds int, values map[string]float64, agents ...Agent) string {
	return texts(w.Look(start.Add(time.Duration(seconds)*time.Second), values, agents))
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestAPeakIsNoAlertAndALongOneIs(t *testing.T) {
	w := &Watch{Limits: Defaults()}
	hot, cool := map[string]float64{"temp.cpu": 97}, map[string]float64{"temp.cpu": 95}
	same(t, "at first", looks(w, 0, hot), "")
	same(t, "after 59 s", looks(w, 59, hot), "")
	same(t, "after 60 s", looks(w, 60, hot), "processor 97°, 1m")
	same(t, "at the limit", looks(w, 61, cool), "")
	same(t, "it counts anew", looks(w, 62, hot), "")
	same(t, "not measured", looks(w, 200, nil), "")
	same(t, "no number", looks(w, 300, map[string]float64{"temp.cpu": math.NaN()}), "")
}

func TestMemoryIsAShare(t *testing.T) {
	w := &Watch{Limits: Limits{"memory": {90, 0}}}
	same(t, "95 of 100", looks(w, 0, map[string]float64{"mem.used": 95, "mem.total": 100}), "memory 95% full, now")
	same(t, "90 of 100", looks(w, 0, map[string]float64{"mem.used": 90, "mem.total": 100}), "")
	same(t, "of an unknown total", looks(w, 0, map[string]float64{"mem.used": 95}), "")
}

func TestAnAgentThatWaits(t *testing.T) {
	w := &Watch{Limits: Defaults()}
	a := Agent{Name: "claude dotfiles", State: "blocked", Since: start}
	same(t, "a minute", looks(w, 60, nil, a), "")
	same(t, "two", looks(w, 120, nil, a), "claude dotfiles waits for you, 2m")
	same(t, "three hours", looks(w, 3*3600, nil, a), "claude dotfiles waits for you, 3h")
	a.State = "running"
	same(t, "one that runs", looks(w, 3*3600, nil, a), "")
	delete(w.Limits, Waiting)
	a.State = "blocked"
	same(t, "switched off", looks(w, 3*3600, nil, a), "")
}

func TestTheUsersLimits(t *testing.T) {
	l := Defaults()
	if err := l.Read(strings.NewReader("# mine\n\nmemory 80 5m # less\ncpu 99.5 1h\ndisk-temperature off\nagent-waits 10m\n")); err != nil {
		t.Fatal(err)
	}
	if l["memory"] != (Limit{80, 5 * time.Minute}) || l["cpu"] != (Limit{99.5, time.Hour}) || l[Waiting] != (Limit{0, 10 * time.Minute}) {
		t.Errorf("limits: %v", l)
	}
	if _, has := l["disk-temperature"]; has {
		t.Error("a limit that is off is still there")
	}
}

func TestTheEdgesOfALimit(t *testing.T) {
	l := Defaults()
	if err := l.Read(strings.NewReader("cpu 1000 24h\nmemory 1 0s")); err != nil {
		t.Error(err)
	}
	a := Agent{Name: "a", State: "blocked", Since: start}
	w := &Watch{Limits: l}
	same(t, "an hour", looks(w, 3600, nil, a), "a waits for you, 1h")
	same(t, "nearly", looks(w, 3599, nil, a), "a waits for you, 59m")
}

func TestAWrongLineIsNamed(t *testing.T) {
	for text, want := range map[string]string{
		"\nmemroy 80 5m":           `line 2: "memroy" has no limit; these have: cpu, `,
		"memory 80":                "needs its limit and a time",
		"memory":                   "needs its limit and a time",
		"memory 80 5m now":         "needs its limit and a time",
		"memory much 5m":           `"much" is no number`,
		"memory 0 5m":              "is no number",
		"memory NaN 5m":            "is no number",
		"memory 1001 5m":           "is no number",
		"memory 80 5":              `"5" is no time`,
		"memory 80 -5m":            "is no time",
		"memory 80 25h":            "is no time",
		"agent-waits 5 10m":        "needs its limit and a time",
		strings.Repeat("a", 1<<17): "too long",
	} {
		if err := Defaults().Read(strings.NewReader(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: got %v, want %q", text, err, want)
		}
	}
}

func TestSpending(t *testing.T) {
	for _, c := range []struct{ name, document, want string }{
		{"no limit", `{"schema":"agent/budget.v1","daily":{"limit_usd":null,"spent_usd":417,"state":"none"},"sessions":[{"agent":"claude","spent_usd":9,"state":"none"}]}`, ""},
		{"within", `{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":1,"state":"ok"}}`, ""},
		{"nearly", `{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":4.5,"state":"warning"}}`, "spent today: $4.50 of $5.00"},
		{"both", `{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":6,"state":"spent"},"session_limit_usd":2,"sessions":[{"agent":"codex","spent_usd":3,"state":"spent"},{"agent":"claude","spent_usd":1,"state":"ok"}]}`,
			"spent today: $6.00 of $5.00|a session of codex: $3.00 of $2.00"},
		{"over, and nobody knows how much", `{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":null,"state":"spent"}}`, ""},
		{"over no limit", `{"schema":"agent/budget.v1","daily":{"limit_usd":null,"spent_usd":5,"state":"spent"}}`, ""},
		{"unknown", `{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":null,"state":"unknown"}}`, ""},
	} {
		got, err := Spending(strings.NewReader(c.document))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		same(t, c.name, texts(got), c.want)
	}
	for _, bad := range []string{"", "dot - graphviz version", `{"schema":"agent/budget.v2"}`} {
		if got, err := Spending(strings.NewReader(bad)); err == nil || got != nil {
			t.Errorf("%q: got %v, %v", bad, got, err)
		}
	}
}

func TestEveryDefaultHasAName(t *testing.T) {
	for name := range Defaults() {
		if !slices.Contains(Names(), name) {
			t.Error(name)
		}
	}
}

func FuzzLimits(f *testing.F) {
	f.Add("memory 80 5m\nagent-waits off")
	f.Fuzz(func(t *testing.T, text string) {
		l := Defaults()
		if l.Read(strings.NewReader(text)) != nil {
			return
		}
		for name, limit := range l {
			if limit.For < 0 || (name != Waiting && !(limit.Most > 0)) {
				t.Errorf("%s: %v", name, limit)
			}
		}
	})
}
