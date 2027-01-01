//go:build linux || darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"fmt"
	"os/user"
	"strconv"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// lines writes what is known about a process; the system leaves out what it
// does not tell this user.
func lines(p collect.Process, uid, folder, command string, threads int) []string {
	if u, err := user.LookupId(uid); err == nil {
		uid = u.Username
	}
	memory, many := "", ""
	if !p.Closed {
		memory = fmt.Sprintf("%d MiB", p.RSS>>20)
	}
	if threads > 0 {
		many = strconv.Itoa(threads)
	}
	out := []string{fmt.Sprintf("%s  %d", p.Name, p.PID), ""}
	for _, l := range [][2]string{
		{"user", uid}, {"folder", folder}, {"parent", strconv.Itoa(p.PPID)}, {"threads", many}, {"memory", memory}, {"command", command},
	} {
		if l[1] == "" {
			l[1] = "n/a"
		}
		out = append(out, fmt.Sprintf("%-10s%s", l[0], l[1]))
	}
	return append(out, "", "any key goes back")
}
