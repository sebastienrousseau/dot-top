// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package host names the collectors for the system dot-top runs on.
package host

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Session is the last report of an AI tool's hook (cli/agent-event.v1).
type Session struct {
	Agent string    `json:"agent"`
	ID    string    `json:"session"`
	State string    `json:"state"`
	Cwd   string    `json:"cwd"`
	Time  time.Time `json:"time"`
}

// agentTools are the programs that report sessions through dot cli hook, by
// the name of their process.
var agentTools = map[string]bool{"claude": true, "codex": true, "gemini": true, "agy": true, "opencode": true, "kiro-cli": true, "crush": true}

// recent is how old a report may be. A tool that was killed reports no end,
// so its last state would stand for ever.
const recent = 24 * time.Hour

// Sessions reads the reports under the state folder of dot. A file that is no
// report is left out.
func Sessions(ctx context.Context, state string, now time.Time) []Session {
	files, err := filepath.Glob(filepath.Join(state, "dot", "cli", "agents", "*", "*.json"))
	if err != nil {
		return nil
	}
	var out []Session
	for _, name := range files {
		if ctx.Err() != nil {
			return out
		}
		info, err := os.Stat(name)
		if err != nil || now.Sub(info.ModTime()) > recent {
			continue
		}
		if s, ok := session(name); ok && s.State != "gone" {
			out = append(out, s)
		}
	}
	return out
}

func session(name string) (s Session, ok bool) {
	f, err := os.Open(name) // #nosec G304 -- one of the files listed above
	if err != nil {
		return s, false
	}
	defer func() { _ = f.Close() }() // read only: nothing is lost
	err = json.NewDecoder(bufio.NewReader(f)).Decode(&s)
	return s, err == nil && s.Agent != "" && s.State != ""
}
