// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package agents

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

// codexLine is what is decoded of a line of a Codex rollout.
type codexLine struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   struct {
		Type  string `json:"type"`
		Model string `json:"model"`
		Info  struct {
			Total codexUsage `json:"total_token_usage"`
			Last  codexUsage `json:"last_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

type codexUsage struct {
	Input  int `json:"input_tokens"` // with those from the cache
	Cached int `json:"cached_input_tokens"`
	Total  int `json:"total_tokens"`
}

// codexKeeps is how long a prompt is taken to stay in the cache. A rollout
// does not tell; OpenAI speaks of five to ten minutes without use, and up to
// an hour.
const codexKeeps = 10 * time.Minute

// codexMarks are in the lines that matter; the others are not decoded.
var codexMarks = [][]byte{[]byte(`"token_count"`), []byte(`"turn_context"`), []byte(`compacted"`)}

func (t *Transcript) takeCodex(b []byte) {
	wanted := slices.ContainsFunc(codexMarks, func(mark []byte) bool { return bytes.Contains(b, mark) })
	var l codexLine
	if !wanted || json.Unmarshal(b, &l) != nil {
		return
	}
	switch {
	case l.Type == "turn_context":
		t.model = l.Payload.Model
	case l.Type == "compacted", l.Payload.Type == "context_compacted":
		t.compacted = true
	case l.Payload.Type == "token_count":
		t.addCodex(&l)
	}
}

// addCodex counts a request. The same count is written again when only the
// limits of the account changed: then the total is the same as before.
func (t *Transcript) addCodex(l *codexLine) {
	last := l.Payload.Info.Last
	if l.Payload.Info.Total.Total == t.total || last.Input <= 0 {
		return
	}
	t.total = l.Payload.Info.Total.Total
	cached := min(max(last.Cached, 0), last.Input)
	// OpenAI keeps the whole prompt without being told: all of it is there
	// for the next request.
	t.add(request{model: t.model, at: l.Timestamp, input: last.Input, cached: cached, written: last.Input - cached, keeps: codexKeeps})
}
