// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"path/filepath"
	"regexp"

	"github.com/sebastienrousseau/dot-top/internal/agents"
)

// Caches follows the transcripts of the sessions, for the health of their
// prompt caches. Projects is the folder where Claude Code keeps them.
type Caches struct {
	Projects string
	known    map[string]*agents.Transcript
}

// id is what a session is called: nothing that could be a pattern or a path.
var id = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

// Of returns the health of each session's cache, by the session's ID. One
// that nobody can tell is not in it: other tools write no such transcript.
func (c *Caches) Of(sessions []Session) map[string]agents.Health {
	out, known := map[string]agents.Health{}, map[string]*agents.Transcript{}
	for _, s := range sessions {
		if s.Agent != "claude" || !id.MatchString(s.ID) {
			continue
		}
		t := c.known[s.ID]
		if t == nil {
			found, err := filepath.Glob(filepath.Join(c.Projects, "*", s.ID+".jsonl"))
			if err != nil || len(found) != 1 {
				continue
			}
			t = &agents.Transcript{Path: found[0]}
		}
		known[s.ID] = t
		if h, ok, err := t.Update(); err == nil && ok {
			out[s.ID] = h
		}
	}
	c.known = known
	return out
}
