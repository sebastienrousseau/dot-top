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

// put writes a file, with the folders that it is in.
func put(t *testing.T, text string, path ...string) {
	t.Helper()
	file := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCachesAreFoundByTheSession(t *testing.T) {
	claude, codex, gemini := t.TempDir(), t.TempDir(), t.TempDir()
	const session, chat = "1234abcd-0000", "9876fedc-0000-1"
	put(t, `{"type":"assistant","timestamp":"2026-12-31T10:00:00Z","message":{"id":"m","usage":{"input_tokens":1,"cache_read_input_tokens":3}}}`+"\n",
		claude, "projects", "-x", session+".jsonl")
	put(t, `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":9},"last_token_usage":{"input_tokens":8,"cached_input_tokens":2}}}}`+"\n",
		codex, "sessions", "2026", "12", "31", "rollout-2026-12-31T10-00-00-abcd-1234.jsonl")
	// Two chats whose names are the same: only the first line tells them apart.
	for project, of := range map[string]string{"mine": chat, "other": "9876fedc-0000-2"} {
		put(t, `{"sessionId":"`+of+`"}`+"\n"+`{"id":"1","type":"gemini","tokens":{"input":10,"cached":4}}`+"\n",
			gemini, "tmp", project, "chats", "session-2026-12-31T10-00-9876fedc.jsonl")
	}
	c := &Caches{Claude: claude, Codex: codex, Gemini: gemini}
	asked := []Session{{Agent: "claude", ID: session}, {Agent: "codex", ID: session}, {Agent: "claude", ID: "../*"}, {Agent: "claude", ID: "no-such-session"}, {Agent: "codex", ID: "abcd-1234"}, {Agent: "gemini", ID: chat}}
	for range 2 {
		got := c.Of(asked)
		if len(got) != 3 || got[session].Hit != 75 || got[chat].Hit != 40 || got["abcd-1234"].Hit != 25 {
			t.Errorf("%+v", got)
		}
	}
	if c.Of(nil); len(c.known) != 0 {
		t.Error("a session that is over is still followed")
	}
}
