// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package term

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestOnlyChangedLinesAreDrawn(t *testing.T) {
	var out bytes.Buffer
	p := NewPainter(&out)
	draw := func(lines ...string) string {
		t.Helper()
		out.Reset()
		if err := p.Draw(lines); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := draw("one", "two"); !strings.Contains(got, "\x1b[2J") || !strings.Contains(got, "\x1b[1;1H\x1b[2Kone") {
		t.Errorf("first: %q", got)
	}
	if got := draw("one", "two"); got != "" {
		t.Errorf("nothing changed, yet %q", got)
	}
	if got := draw("one", "TWO"); got != "\x1b[?2026h\x1b[2;1H\x1b[2KTWO\x1b[?2026l" {
		t.Errorf("one line changed: %q", got)
	}
	p.Forget()
	if got := draw("one", "TWO"); !strings.Contains(got, "one") {
		t.Errorf("after a new size: %q", got)
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("gone") }

func TestATerminalThatIsGoneIsAnError(t *testing.T) {
	p := NewPainter(broken{})
	if p.Start() == nil || p.Draw([]string{"x"}) == nil || p.Stop() == nil {
		t.Error("no error")
	}
}

func TestKeys(t *testing.T) {
	for in, want := range map[string][]string{
		"q": {"q"}, "\x03": {"ctrl+c"}, "\r": {"enter"}, "\x7f": {"backspace"}, " ": {"space"}, "\x1b": {"esc"},
		"\x1b[A\x1bOBj": {"up", "down", "j"}, "\x1b[5~\x1b[F": {"pgup", "end"}, "é": {"é"},
		"\x1b[1;5Cq": {"q"}, "\x1bqx": {"x"}, "\x1b[": nil, "\x01\xff": nil,
	} {
		if got := Keys([]byte(in)); !slices.Equal(got, want) {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func FuzzKeys(f *testing.F) {
	f.Add([]byte("\x1b[A\x1b[1;5Cq\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, k := range Keys(b) {
			if k == "" || strings.ContainsAny(k, "\x1b\x00") {
				t.Errorf("%q gave the key %q", b, k)
			}
		}
	})
}
