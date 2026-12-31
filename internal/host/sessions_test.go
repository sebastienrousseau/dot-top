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

func TestCachesAreFoundByTheSession(t *testing.T) {
	claude, codex := t.TempDir(), t.TempDir()
	projects := filepath.Join(claude, "projects")
	const session = "1234abcd-0000"
	line := `{"type":"assistant","timestamp":"2026-12-31T10:00:00Z","message":{"id":"m","usage":{"input_tokens":1,"cache_read_input_tokens":3}}}` + "\n"
	if err := os.MkdirAll(filepath.Join(projects, "-x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projects, "-x", session+".jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	rollouts := filepath.Join(codex, "sessions", "2026", "12", "31")
	if err := os.MkdirAll(rollouts, 0o750); err != nil {
		t.Fatal(err)
	}
	line = `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":9},"last_token_usage":{"input_tokens":8,"cached_input_tokens":2}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(rollouts, "rollout-2026-12-31T10-00-00-abcd-1234.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Caches{Claude: claude, Codex: codex}
	asked := []Session{{Agent: "claude", ID: session}, {Agent: "codex", ID: session}, {Agent: "claude", ID: "../*"}, {Agent: "claude", ID: "no-such-session"}, {Agent: "codex", ID: "abcd-1234"}}
	for range 2 {
		got := c.Of(asked)
		if len(got) != 2 || got[session].Hit != 75 || got["abcd-1234"].Hit != 25 {
			t.Errorf("%+v", got)
		}
	}
	if c.Of(nil); len(c.known) != 0 {
		t.Error("a session that is over is still followed")
	}
}
