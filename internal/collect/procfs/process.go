// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"bytes"
	"context"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Processes lists every process and how busy it was since the last Sample.
// Reading some hundred files costs more than all else dot-top does, so it
// happens every other second.
type Processes struct {
	Root     string // "/proc"
	PageSize uint64
	Hz       uint64 // clock ticks in a second
	// Folders names the programs whose working folder is read as well.
	Folders map[string]bool
	file    reader
	path    []byte
	last    map[identity]uint64
	next    map[identity]uint64
	at      time.Time
}

// identity names one process for good: a PID alone is used again.
type identity struct {
	pid   int
	start uint64
}

// Name implements collect.Collector.
func (*Processes) Name() string { return "proc" }

// Interval implements collect.Collector.
func (*Processes) Interval() time.Duration { return 2 * time.Second }

// Caps implements collect.Collector.
func (*Processes) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "proc", Supported: true}}
}

// Collect implements collect.Collector. A process that ends while the list is
// read is left out: that is no error.
func (p *Processes) Collect(ctx context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	names, err := pids(p.Root)
	if err != nil {
		return err
	}
	if p.last == nil {
		p.last, p.next = make(map[identity]uint64), make(map[identity]uint64)
	}
	clear(p.next)
	ticksSince := dst.Time.Sub(p.at).Seconds() * float64(p.Hz)
	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		proc, used, ok := p.one(name)
		if !ok {
			continue
		}
		id := identity{proc.PID, proc.Start}
		if before, seen := p.last[id]; seen && used >= before && ticksSince > 0 {
			proc.CPU = 100 * float64(used-before) / ticksSince
		}
		p.next[id] = used
		dst.Processes = append(dst.Processes, proc)
	}
	p.last, p.next, p.at = p.next, p.last, dst.Time
	return nil
}

// one reads a process; ok is false when it has ended.
func (p *Processes) one(name string) (proc collect.Process, used uint64, ok bool) {
	p.path = append(append(append(p.path[:0], p.Root...), '/'), name...)
	b, err := p.file.read(string(append(p.path, "/stat"...)))
	if err != nil {
		return proc, 0, false
	}
	if proc, used, ok = parseStat(b); !ok {
		return proc, 0, false
	}
	proc.RSS *= p.PageSize
	if p.Folders[proc.Name] {
		proc.Folder, _ = os.Readlink(string(append(p.path, "/cwd"...))) // empty when it is another user's
	}
	return proc, used, true
}

// pids lists the folders of processes.
func pids(root string) ([]string, error) {
	f, err := os.Open(root) // #nosec G304 -- /proc, or a test's folder
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	kept := names[:0]
	for _, n := range names {
		if _, err := strconv.ParseUint(n, 10, 31); err == nil {
			kept = append(kept, n)
		}
	}
	return kept, nil
}

// parseStat reads /proc/PID/stat; RSS is still in pages. The name is between
// the first "(" and the last ")", since it may hold both, and blanks.
func parseStat(b []byte) (p collect.Process, used uint64, ok bool) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return p, 0, false
	}
	pid, okPID := processID(bytes.TrimSpace(b[:open]))
	state, rest := word(b[end+1:])
	ppid, rest := word(rest)
	parent, okParent := processID(ppid)
	var times [2]uint64 // utime and stime, words 14 and 15 of proc_pid_stat(5)
	rest = skip(rest, 9)
	okTimes := numbers(rest, times[:])
	var start, rss [1]uint64 // words 22 and 24
	rest = skip(rest, 8)
	okStart := numbers(rest, start[:])
	okRSS := numbers(skip(rest, 2), rss[:])
	if !okPID || !okParent || !okTimes || !okStart || !okRSS || !isState(state) {
		return p, 0, false
	}
	return collect.Process{
		PID: pid, PPID: parent,
		Start: start[0], Name: string(b[open+1 : end]), State: state[0],
		CPU: math.NaN(), RSS: rss[0],
	}, times[0] + times[1], true
}

// processID reads a PID. The kernel's fit 31 bits; anything else is no PID.
func processID(b []byte) (pid int, ok bool) {
	n, ok := number(b)
	if !ok || len(b) > 10 || n > math.MaxInt32 {
		return 0, false
	}
	return int(n), true
}

// isState reports whether w is a process state: one letter.
func isState(w []byte) bool {
	return len(w) == 1 && (w[0]|0x20) >= 'a' && (w[0]|0x20) <= 'z'
}
