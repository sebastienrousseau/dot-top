// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// StartOf returns when a process started, in the kernel's unit.
func StartOf(root string, pid int) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "stat")) // #nosec G304 -- a process's own file
	if err != nil {
		return 0, err
	}
	p, _, ok := parseStat(b)
	if !ok {
		return 0, fmt.Errorf("unknown format: %s/%d/stat", root, pid)
	}
	return p.Start, nil
}

// Detail is what a person wants to know about one process. A text that the
// system does not give, such as another user's folder, is empty.
type Detail struct {
	Command, Folder, User string
	Threads               int
}

// DetailOf reads the Detail of a process if it still is the one that started
// at start.
func DetailOf(root string, pid int, start uint64) (d Detail, ok bool) {
	dir := filepath.Join(root, strconv.Itoa(pid))
	command, _ := os.ReadFile(filepath.Join(dir, "cmdline")) // #nosec G304 -- as above; empty when it fails
	status, _ := os.ReadFile(filepath.Join(dir, "status"))   // #nosec G304 -- as above
	d.Folder, _ = os.Readlink(filepath.Join(dir, "cwd"))
	d.Command = strings.TrimSpace(string(bytes.ReplaceAll(command, []byte{0}, []byte{' '})))
	for line := range strings.Lines(string(status)) {
		name, value, _ := strings.Cut(line, ":")
		switch f := strings.Fields(value); {
		case name == "Uid" && len(f) > 0:
			d.User = f[0]
		case name == "Threads" && len(f) > 0:
			d.Threads, _ = strconv.Atoi(f[0])
		}
	}
	now, err := StartOf(root, pid)
	return d, err == nil && now == start
}
