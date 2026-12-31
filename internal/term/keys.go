// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package term

import (
	"bytes"
	"unicode/utf8"
)

// sequences are what terminals send for keys without a letter.
var sequences = []struct{ bytes, key string }{
	{"\x1b[A", "up"}, {"\x1bOA", "up"}, {"\x1b[B", "down"}, {"\x1bOB", "down"},
	{"\x1b[C", "right"}, {"\x1bOC", "right"}, {"\x1b[D", "left"}, {"\x1bOD", "left"},
	{"\x1b[5~", "pgup"}, {"\x1b[6~", "pgdown"}, {"\x1b[H", "home"}, {"\x1bOH", "home"}, {"\x1b[1~", "home"},
	{"\x1b[F", "end"}, {"\x1bOF", "end"}, {"\x1b[4~", "end"},
}

// Keys names the keys in what one read of a terminal gave. A sequence it does
// not know is no key: its letters are not taken for some.
func Keys(b []byte) []string {
	var keys []string
	for len(b) > 0 {
		k, n := key(b)
		if k != "" {
			keys = append(keys, k)
		}
		b = b[n:]
	}
	return keys
}

func key(b []byte) (name string, length int) {
	switch b[0] {
	case 0x03:
		return "ctrl+c", 1
	case '\r', '\n':
		return "enter", 1
	case 0x7f, 0x08:
		return "backspace", 1
	case ' ':
		return "space", 1
	case 0x1b:
		return escape(b)
	}
	r, n := utf8.DecodeRune(b)
	if r < ' ' || r == utf8.RuneError {
		return "", n
	}
	return string(r), n
}

func escape(b []byte) (name string, length int) {
	for _, s := range sequences {
		if bytes.HasPrefix(b, []byte(s.bytes)) {
			return s.key, len(s.bytes)
		}
	}
	if len(b) == 1 {
		return "esc", 1
	}
	if b[1] != '[' && b[1] != 'O' {
		return "", 2 // alt and a letter
	}
	for i := 2; i < len(b); i++ {
		if b[i] >= '@' && b[i] <= '~' {
			return "", i + 1
		}
	}
	return "", len(b)
}
