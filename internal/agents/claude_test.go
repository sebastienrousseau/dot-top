// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)

// said is a line for a request; hour says that the cache keeps it that long.
func said(id, model string, minute, input, written, cached int, hour bool) string {
	long := 0
	if hour {
		long = written
	}
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":%q,"content":[{"text":"\"usage\" secret"}],"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation":{"ephemeral_1h_input_tokens":%d}}}}`+"\n",
		start.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339), id, model, input, written, cached, long)
}

const compact = `{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-31T09:00:00Z"}` + "\n"

func updated(t *testing.T, tr *Transcript) Health {
	t.Helper()
	h, ok, err := tr.Update()
	if err != nil || !ok {
		t.Fatalf("no health: %v", err)
	}
	return h
}

func file(t *testing.T, lines ...string) *Transcript {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Transcript{Path: path}
}

func (t *Transcript) grow(test *testing.T, text string) {
	test.Helper()
	f, err := os.OpenFile(t.Path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		test.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(text); err != nil {
		test.Fatal(err)
	}
}

func TestEachMissHasItsReason(t *testing.T) {
	begin := said("a", "opus", 0, 10, 20000, 0, false)
	for name, c := range map[string]struct{ then, want string }{
		"read from the cache":    {said("b", "opus", 1, 10, 100, 20000, false), ""},
		"another model":          {said("b", "haiku", 1, 10, 20000, 0, false), "another model"},
		"compacted":              {compact + said("b", "opus", 1, 10, 9000, 0, false), "compacted"},
		"after its five minutes": {said("b", "opus", 12, 10, 20000, 0, false), "idle 12m0s"},
		"none of these":          {said("b", "opus", 1, 10, 20000, 0, false), "the prompt changed"},
	} {
		if got := updated(t, file(t, begin, c.then)).Miss; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// What is kept for an hour is not lost after twelve minutes.
	long := file(t, said("a", "opus", 0, 10, 20000, 0, true), said("b", "opus", 12, 10, 20000, 0, true))
	if got := updated(t, long).Miss; got != "the prompt changed" {
		t.Errorf("kept for an hour: %q", got)
	}
	tiny := file(t, said("a", "opus", 0, 10, 2000, 0, false), said("b", "opus", 60, 10, 2000, 0, false))
	if got := updated(t, tiny).Miss; got != "" {
		t.Errorf("a miss of 2000 tokens is told: %q", got)
	}
}

func TestARequestCountsOnce(t *testing.T) {
	side := strings.Replace(said("x", "haiku", 1, 90000, 0, 0, false), `"type"`, `"isSidechain":true,"type"`, 1)
	tr := file(t, said("a", "opus", 0, 100, 900, 0, false), side, said("b", "opus", 1, 100, 0, 900, false), said("b", "opus", 1, 100, 0, 900, false))
	if h := updated(t, tr); h.Context != 1000 || h.Hit != 45 {
		t.Errorf("%+v, want 1000 tokens and 45%%", h)
	}
}

func TestOnlyWhatIsNewIsRead(t *testing.T) {
	tr := file(t, said("a", "opus", 0, 0, 1000, 0, false))
	updated(t, tr)
	next := said("b", "opus", 1, 0, 0, 1000, false)
	tr.grow(t, next[:40]) // half a line, as it is being written
	if h := updated(t, tr); h.Hit != 0 {
		t.Errorf("half a line gave %+v", h)
	}
	tr.grow(t, next[40:])
	if h := updated(t, tr); h.Hit != 50 {
		t.Errorf("%+v, want 50%%", h)
	}
	if err := os.WriteFile(tr.Path, []byte(said("c", "opus", 2, 0, 500, 0, false)), 0o600); err != nil {
		t.Fatal(err)
	}
	if h := updated(t, tr); h.Context != 500 || h.Hit != 0 {
		t.Errorf("another, shorter file gave %+v", h)
	}
}

func TestTheStartOfALongTranscriptIsPassedOver(t *testing.T) {
	filler := `{"type":"user","message":{"content":"` + strings.Repeat("x", 100<<10) + `"}}` + "\n"
	huge := `{"type":"assistant","usage":"` + strings.Repeat("y", longest) + `"}` + "\n"
	tr := file(t, said("a", "old", 0, 7, 0, 0, false), strings.Repeat(filler, 50), huge, said("b", "opus", 1, 0, 0, 1000, false))
	if h := updated(t, tr); h.Context != 1000 || h.Hit != 100 || len(tr.last) != 1 {
		t.Errorf("%+v from %d requests", h, len(tr.last))
	}
}

func TestNoTranscript(t *testing.T) {
	if _, _, err := (&Transcript{Path: filepath.Join(t.TempDir(), "none")}).Update(); err == nil {
		t.Error("no error")
	}
	if h, ok, err := file(t, "{}\n", "not json \"usage\"\n").Update(); ok || err != nil {
		t.Errorf("%+v %v %v", h, ok, err)
	}
}
