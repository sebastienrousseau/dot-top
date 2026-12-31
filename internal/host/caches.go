// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"path/filepath"
	"regexp"
	"slices"

	"github.com/sebastienrousseau/dot-top/internal/agents"
)

// Caches follows the transcripts of the sessions, for the health of their
// prompt caches.
type Caches struct {
	Claude string // the folder of settings of Claude Code
	Codex  string // and of Codex
	Gemini string // and of Gemini CLI
	known  map[string]*agents.Transcript
}

// id is what a session is called: nothing that could be a pattern or a path.
var id = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

// Of returns the health of each session's cache, by the session's ID. One
// that nobody can tell is not in it: other tools write no such transcript.
func (c *Caches) Of(sessions []Session) map[string]agents.Health {
	out, known := map[string]agents.Health{}, map[string]*agents.Transcript{}
	for _, s := range sessions {
		t := c.known[s.ID]
		if t == nil {
			t = c.find(s)
		}
		if t == nil {
			continue
		}
		known[s.ID] = t
		if h, ok, err := t.Update(); err == nil && ok {
			out[s.ID] = h
		}
	}
	c.known = known
	return out
}

// find looks for the one transcript of a session.
func (c *Caches) find(s Session) *agents.Transcript {
	patterns := map[string]string{
		"claude": filepath.Join(c.Claude, "projects", "*", s.ID+".jsonl"),
		"codex":  filepath.Join(c.Codex, "sessions", "*", "*", "*", "rollout-*-"+s.ID+".jsonl"),
		"gemini": filepath.Join(c.Gemini, "tmp", "*", "chats", "session-*-"+s.ID[:min(8, len(s.ID))]+".jsonl"),
	}
	pattern, ok := patterns[s.Agent]
	if !ok || !id.MatchString(s.ID) {
		return nil
	}
	found, err := filepath.Glob(pattern)
	if s.Agent == "gemini" {
		found = slices.DeleteFunc(found, func(f string) bool { return !agents.IsGemini(f, s.ID) })
	}
	if err != nil || len(found) != 1 {
		return nil
	}
	return &agents.Transcript{Path: found[0], Tool: s.Agent}
}
