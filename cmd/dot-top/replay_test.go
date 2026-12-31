// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/record"
)

// recordedAt makes a record for each of the seconds after noon.
func recordedAt(seconds ...int64) *player {
	noon := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local).Unix()
	r := &player{}
	for i, s := range seconds {
		cpu, memory := 12.5, uint64(300<<20)
		r.records = append(r.records, record.Record{
			Time: noon + s, Seconds: 10,
			Metrics: map[string]float64{"cpu.total": float64(i), "mem.used": 1 << 30, "mem.total": 4 << 30, "temp.cpu": 61, "disk.read": 1, "disk.write": 2, "net.down": 3, "net.up": 4},
			Agents:  []record.Agent{{Tool: "claude", Folder: "/shop", State: "running", CPU: &cpu, Memory: &memory}, {Tool: "codex", Folder: "/till", State: "idle"}},
		})
	}
	return r
}

func TestSeek(t *testing.T) {
	r := recordedAt(0, 10, 20, 30, 40, 50, 60, 70, 4000, 4010, 8000)
	for _, step := range []struct {
		key  string
		want int
	}{
		{"home", 0}, {"left", 0}, {"right", 6}, {"left", 0}, {"right", 6}, {"right", 8}, // over the gap
		{"left", 7}, {"right", 8}, {"down", 10}, {"right", 10}, {"up", 9}, {"end", 10}, {"home", 0}, {"down", 8}, {"x", 8},
	} {
		if r.move(step.key); r.at != step.want {
			t.Errorf("%s: at %d, want %d", step.key, r.at, step.want)
		}
	}
}

func TestAMomentOfARecording(t *testing.T) {
	r := recordedAt(0, 10, 20)
	r.at = 1
	text := strings.Join(r.shown(100, 30), "\n")
	for _, part := range []string{"cpu      1%", "mem    1.0G", "cpu 61°", "12.5   300M claude   /shop", "n/a    n/a codex    /till", "12:00:10  2 of 3"} {
		if !strings.Contains(text, part) {
			t.Errorf("%q is not in:\n%s", part, text)
		}
	}
	if strings.Contains(text, "processes") {
		t.Error("processes are shown, and none was recorded")
	}
	for _, size := range [][2]int{{1, 1}, {20, 4}, {34, 10}, {60, 12}, {200, 60}} {
		lines := r.shown(size[0], size[1])
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if len([]rune(l)) > size[0] {
				t.Errorf("%v: %q is too wide", size, l)
			}
		}
	}
}

func TestReplayOfNothing(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if code, out, _ := runCapture("record", "--json"); code != 0 || !strings.Contains(out, `"days":[]`) {
		t.Errorf("%d %q", code, out)
	}
	if code, _, stderr := runCapture("record", "show"); code != exitFailed || !strings.Contains(stderr, "nothing recorded") {
		t.Errorf("%d %q", code, stderr)
	}
}

func TestAMonthIsThinnedOut(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := &record.Recorder{Folder: recordings(), Keep: keepDays}
	if err := r.Open(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for i := range int64(90) {
		if err := r.Add(record.Record{Time: now - 90 + i, Seconds: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	checkDays(t)
	got, err := thinned(30)
	if err != nil || len(got) != 3 || got[1].Time-got[0].Time != 30 {
		t.Errorf("%d records, %v", len(got), err)
	}
}

func checkDays(t *testing.T) {
	t.Helper()
	var doc recordedDocument
	code, out, stderr := runCapture("record", "show", "--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 {
		t.Fatalf("%d %q %q: %v", code, out, stderr, err)
	}
	if n := len(doc.Days); doc.Schema != "top/record.v1" || n < 1 || n > 2 || doc.Days[0].Bytes == 0 { // 2: midnight
		t.Errorf("%+v", doc)
	}
}
