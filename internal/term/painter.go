// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package term draws lines on a terminal and reads keys from it.
package term

import (
	"io"
	"strconv"
)

// Painter draws a screen, and after that only the lines that changed.
type Painter struct {
	out  io.Writer
	last []string
	buf  []byte
}

// NewPainter returns a Painter for an empty screen.
func NewPainter(out io.Writer) *Painter { return &Painter{out: out} }

// Start opens the terminal's second screen, so that what was there comes
// back at the end, and hides the cursor.
func (p *Painter) Start() error {
	_, err := io.WriteString(p.out, "\x1b[?1049h\x1b[?25l")
	return err
}

// Stop gives the terminal back.
func (p *Painter) Stop() error {
	_, err := io.WriteString(p.out, "\x1b[0m\x1b[?25h\x1b[?1049l")
	return err
}

// Forget draws every line the next time: the window changed.
func (p *Painter) Forget() { p.last = nil }

// Draw shows lines from the top. Terminals that know mode 2026 show them all
// at once; the others ignore it.
func (p *Painter) Draw(lines []string) error {
	p.buf = append(p.buf[:0], "\x1b[?2026h"...)
	start := len(p.buf)
	if p.last == nil {
		p.buf = append(p.buf, "\x1b[2J"...)
	}
	for i, l := range lines {
		if i < len(p.last) && p.last[i] == l {
			continue
		}
		p.buf = append(p.buf, "\x1b["...)
		p.buf = strconv.AppendInt(p.buf, int64(i+1), 10)
		p.buf = append(p.buf, ";1H\x1b[2K"...)
		p.buf = append(p.buf, l...)
	}
	if len(p.buf) == start {
		return nil
	}
	p.buf = append(p.buf, "\x1b[?2026l"...)
	p.last = append(p.last[:0], lines...)
	if p.last == nil {
		p.last = []string{}
	}
	_, err := p.out.Write(p.buf)
	return err
}
