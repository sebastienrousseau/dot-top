// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package procfs measures a Linux host from the text files of /proc. The
// collectors take the folder to read, so their tests run on fixtures and on
// every system. Rates need two readings: a first Collect returns only what
// needs one, and leaves the rates out (AGENTS.md, "No invented numbers").
package procfs

import (
	"bytes"
	"errors"
	"io"
	"os"
	"time"
)

// reader reads small files again and again into one buffer.
type reader struct{ buf []byte }

// read returns the whole file; it is overwritten by the next read.
func (r *reader) read(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the caller's fixed names under /proc
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only: nothing is lost
	if r.buf == nil {
		r.buf = make([]byte, 16<<10)
	}
	n := 0
	for {
		m, err := f.Read(r.buf[n:])
		n += m
		if errors.Is(err, io.EOF) {
			return r.buf[:n], nil
		}
		if err != nil {
			return nil, err
		}
		if n == len(r.buf) {
			r.buf = append(r.buf, make([]byte, len(r.buf))...)
		}
	}
}

// line cuts the first line off b.
func line(b []byte) (first, rest []byte) {
	first, rest, _ = bytes.Cut(b, []byte{'\n'})
	return first, rest
}

// word cuts the first blank-separated word off b.
func word(b []byte) (first, rest []byte) {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t') {
		i++
	}
	j := i
	for j < len(b) && b[j] != ' ' && b[j] != '\t' {
		j++
	}
	return b[i:j], b[j:]
}

// skip cuts n words off b.
func skip(b []byte, n int) []byte {
	for ; n > 0; n-- {
		_, b = word(b)
	}
	return b
}

// number reads digits; ok is false when b is empty or holds anything else.
func number(b []byte) (n uint64, ok bool) {
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	return n, len(b) > 0
}

// numbers reads the first len(dst) words of b as numbers.
func numbers(b []byte, dst []uint64) bool {
	for i := range dst {
		var w []byte
		var ok bool
		w, b = word(b)
		if dst[i], ok = number(w); !ok {
			return false
		}
	}
	return true
}

// rate is a counter's change per second. ok is false without an earlier
// reading, and when the counter went back: a device was replaced.
func rate(before, now uint64, elapsed time.Duration) (perSecond float64, ok bool) {
	if elapsed <= 0 || now < before {
		return 0, false
	}
	return float64(now-before) / elapsed.Seconds(), true
}
