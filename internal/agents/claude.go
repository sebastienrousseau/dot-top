// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package agents reads how well a session of Claude Code, Codex or
// Gemini CLI uses its prompt cache. It takes only numbers, names of models and times from a transcript:
// no prompt, answer or file is decoded.
package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

// Health is the state of a session's prompt cache.
type Health struct {
	Model   string  // of the last request
	Context int     // its tokens
	Hit     float64 // percent of the last requests' tokens that came from the cache
	Miss    string  // why the cache was last missed; empty when it was not
	MissAt  time.Time
}

const (
	first   = 4 << 20 // how much of a transcript is read at first: they grow beyond 100 MB
	longest = 1 << 20 // a longer line holds a file, and is passed over
	window  = 50      // requests that Hit is about
	small   = 4096    // tokens: below, a miss costs nothing worth a word
)

// request is what one request to the model used.
type request struct {
	model          string
	at             time.Time
	input, cached  int
	written        int
	keeps          time.Duration // how long what it wrote stays in the cache
	afterCompacted bool
}

// Transcript follows one file. The zero value with a Path is ready.
type Transcript struct {
	Path string
	Tool string // that wrote it: claude, codex or gemini

	offset    int64
	seen      string // the last message: one is written in several lines
	model     string // Codex: of the requests that follow
	total     int    // Codex: tokens so far, which tells a request from a repeat
	compacted bool
	last      []request
	miss      string
	missAt    time.Time
}

// line is what is decoded of a line; encoding/json passes over the rest.
type line struct {
	Type      string    `json:"type"`
	Subtype   string    `json:"subtype"`
	Sidechain bool      `json:"isSidechain"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			Input    int `json:"input_tokens"`
			Written  int `json:"cache_creation_input_tokens"`
			Cached   int `json:"cache_read_input_tokens"`
			Creation struct {
				Hour int `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

// Update reads what is new. ok is false until a request was seen.
func (t *Transcript) Update() (h Health, ok bool, err error) {
	f, err := os.Open(t.Path)
	if err != nil {
		return h, false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return h, false, err
	}
	partial := t.begin(info.Size())
	if t.offset < info.Size() {
		if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
			return h, false, err
		}
		if err := t.read(bufio.NewReaderSize(f, 64<<10), partial); err != nil {
			return h, false, err
		}
	}
	h, ok = t.health()
	return h, ok, nil
}

// begin chooses where to read from. partial says that this is in the middle
// of a line. A file that became shorter is another one.
func (t *Transcript) begin(size int64) (partial bool) {
	if size < t.offset {
		*t = Transcript{Path: t.Path, Tool: t.Tool}
	}
	if t.offset == 0 && size > first {
		t.offset = size - first
		return true
	}
	return false
}

// read takes whole lines only: the last one may still be being written.
func (t *Transcript) read(r *bufio.Reader, partial bool) error {
	var whole []byte
	size := int64(0)
	for {
		part, err := r.ReadSlice('\n')
		size += int64(len(part))
		if len(whole)+len(part) <= longest {
			whole = append(whole, part...)
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return err
		}
		if !partial && int64(len(whole)) == size {
			switch t.Tool {
			case "codex":
				t.takeCodex(whole)
			case "gemini":
				t.takeGemini(whole)
			default:
				t.take(whole)
			}
		}
		t.offset += size
		whole, size, partial = whole[:0], 0, false
	}
}

func (t *Transcript) take(b []byte) {
	if !bytes.Contains(b, []byte(`"usage"`)) && !bytes.Contains(b, []byte(`"compact_boundary"`)) {
		return
	}
	var l line
	if json.Unmarshal(b, &l) != nil || l.Sidechain {
		return
	}
	switch {
	case l.Type == "system" && l.Subtype == "compact_boundary":
		t.compacted = true
	case l.Type == "assistant" && l.Message.ID != t.seen && l.tokens() > 0:
		t.seen = l.Message.ID
		t.add(l.request())
	}
}

// tokens is the size of the request; an answer that the tool wrote itself,
// such as an error, has none.
func (l *line) tokens() int {
	u := l.Message.Usage
	return max(u.Input, 0) + max(u.Written, 0) + max(u.Cached, 0)
}

func (l *line) request() request {
	u := l.Message.Usage
	r := request{model: l.Message.Model, at: l.Timestamp, input: l.tokens(), cached: max(u.Cached, 0), written: max(u.Written, 0), keeps: 5 * time.Minute}
	if u.Creation.Hour > 0 {
		r.keeps = time.Hour
	}
	return r
}

func (t *Transcript) add(now request) {
	now.afterCompacted, t.compacted = t.compacted, false
	if n := len(t.last); n > 0 {
		if why := missed(t.last[n-1], now); why != "" {
			t.miss, t.missAt = why, now.at
		}
	}
	t.append(now)
}

// append keeps the last requests.
func (t *Transcript) append(now request) {
	if len(t.last) == window {
		t.last = append(t.last[:0], t.last[1:]...)
	}
	t.last = append(t.last, now)
}

// missed says why most of what was in the cache was not read from it, or
// nothing when it was. The transcript does not hold the reason: it is told
// from what changed between the two requests.
func missed(before, now request) string {
	there := before.cached + before.written
	if there < small || now.cached >= there/2 {
		return ""
	}
	switch idle := now.at.Sub(before.at); {
	case now.afterCompacted:
		return "compacted"
	case now.model != before.model:
		return "another model"
	case idle > before.keeps:
		return "idle " + idle.Round(time.Minute).String()
	}
	return "the prompt changed"
}

func (t *Transcript) health() (h Health, ok bool) {
	if len(t.last) == 0 {
		return h, false
	}
	all, cached := 0, 0
	for _, r := range t.last {
		all += r.input
		cached += r.cached
	}
	now := t.last[len(t.last)-1]
	h = Health{Model: now.model, Context: now.input, Hit: 100 * float64(cached) / float64(all), Miss: t.miss, MissAt: t.missAt}
	return h, true
}
