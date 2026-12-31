// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionsThatAreOverAreLeftOut(t *testing.T) {
	state := t.TempDir()
	now := time.Now()
	for name, f := range map[string]struct {
		text string
		age  time.Duration
	}{
		"claude/a": {`{"agent":"claude","state":"blocked","cwd":"/x","time":"2026-12-31T10:00:00Z"}`, 0},
		"claude/b": {`{"agent":"claude","state":"gone","cwd":"/x","time":"2026-12-31T10:00:00Z"}`, 0},
		"codex/c":  {`{"agent":"codex","state":"running","cwd":"/x","time":"2026-12-29T10:00:00Z"}`, 25 * time.Hour},
		"codex/d":  {`{"agent":`, 0},
		"codex/e":  {`{}`, 0},
	} {
		path := filepath.Join(state, "dot", "cli", "agents", name+".json")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now, now.Add(-f.age)); err != nil {
			t.Fatal(err)
		}
	}
	got := Sessions(context.Background(), state, now)
	if len(got) != 1 || got[0].Agent != "claude" || got[0].State != "blocked" {
		t.Errorf("sessions: %+v", got)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Sessions(ended, state, now); len(got) != 0 {
		t.Errorf("after the end: %+v", got)
	}
}
