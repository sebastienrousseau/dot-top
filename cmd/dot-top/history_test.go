//go:build linux || darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/record"
)

// oneSession leaves the report of one running session, as its hook does.
func oneSession(t *testing.T) {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	name := filepath.Join(state, "dot", "cli", "agents", "claude", "one.json")
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(`{"agent":"claude","session":"one","state":"running","cwd":"/shop","time":"2026-12-31T10:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// recordForAMoment looks every second for a moment, and meanwhile tries a second
// recorder.
func recordForAMoment(t *testing.T) {
	t.Helper()
	before := every
	every = time.Second
	t.Cleanup(func() { every = before })
	r := &record.Recorder{Folder: recordings(), Keep: keepDays}
	if err := r.Open(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	watch, err := newAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if err := recordUntil(ctx, r, &teller{alerts: watch, stderr: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runCapture("record", "start"); code != exitFailed || !strings.Contains(stderr, "already") {
		t.Errorf("a second recorder: %d %q", code, stderr)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordThenReport(t *testing.T) {
	oneSession(t)
	if _, out, _ := runCapture("report"); !strings.Contains(out, "nothing recorded") {
		t.Errorf("before: %q", out)
	}
	recordForAMoment(t)
	// Two days, should midnight pass while this runs.
	code, out, stderr := runCapture("report", "--by", "project", "--days", "2", "--json")
	var doc reportDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 0 {
		t.Fatalf("%d %q %q: %v", code, out, stderr, err)
	}
	if doc.Schema != reportSchema || doc.Seconds < 2 {
		t.Errorf("%+v", doc)
	}
	if want := []record.Row{{Name: "/shop", Running: doc.Seconds}}; !slices.Equal(doc.Rows, want) {
		t.Errorf("rows %+v, want %+v", doc.Rows, want)
	}
	if _, out, _ = runCapture("report", "show", "--days", "2"); !strings.Contains(out, "n/a  claude") {
		t.Errorf("as text: %q", out)
	}
}

func TestSpan(t *testing.T) {
	for s, want := range map[int]string{0: "0s", 59: "59s", 720: "12m", 11100: "3h05m"} {
		if got := span(s); got != want {
			t.Errorf("%d = %q, want %q", s, got, want)
		}
	}
}
