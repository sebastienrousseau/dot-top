// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"time"
)

// geminiLine is what is decoded of a line of a chat of Gemini CLI.
type geminiLine struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Model     string    `json:"model"`
	Tokens    struct {
		Input  int `json:"input"` // with those from the cache
		Cached int `json:"cached"`
	} `json:"tokens"`
}

// takeGemini counts a request. An answer is written again when it calls a
// tool. Google keeps a prompt when it can and promises nothing, so what is
// not in the cache was not lost by a change: nothing is noted as written, and
// no miss gets a reason.
func (t *Transcript) takeGemini(b []byte) {
	var l geminiLine
	if !bytes.Contains(b, []byte(`"tokens"`)) || json.Unmarshal(b, &l) != nil {
		return
	}
	if l.Type != "gemini" || l.ID == t.seen || l.Tokens.Input <= 0 {
		return
	}
	t.seen = l.ID
	t.append(request{model: l.Model, at: l.Timestamp, input: l.Tokens.Input, cached: min(max(l.Tokens.Cached, 0), l.Tokens.Input)})
}

// IsGemini says whether a chat is of that session: its name has only the
// first eight characters of the session's ID, its first line has all.
func IsGemini(path, session string) bool {
	f, err := os.Open(path) // #nosec G304 -- found below the settings of Gemini CLI
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReaderSize(f, 4096).ReadSlice('\n')
	var head struct {
		Session string `json:"sessionId"`
	}
	return err == nil && json.Unmarshal(line, &head) == nil && head.Session == session
}
