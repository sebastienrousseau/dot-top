// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"fmt"
	"os"
	"os/user"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/collect/procfs"
)

// Collectors returns what can be measured on Linux.
func Collectors() []collect.Collector {
	const proc = "/proc"
	return []collect.Collector{
		&procfs.CPU{Root: proc},
		&procfs.Memory{Root: proc},
		&procfs.Disk{Root: proc, Sys: "/sys/block"},
		&procfs.Network{Root: proc},
		// Linux counts these ticks at 100 a second on every platform Go has.
		&procfs.Processes{Root: proc, PageSize: uint64(os.Getpagesize()), Hz: 100, Folders: agentTools}, // #nosec G115 -- a page size is positive
	}
}

// Detail returns lines about a process, or nil when it has ended.
func Detail(p collect.Process) []string {
	d, ok := procfs.DetailOf("/proc", p.PID, p.Start)
	if !ok {
		return nil
	}
	if u, err := user.LookupId(d.User); err == nil {
		d.User = u.Username
	}
	orNone := func(s string) string {
		if s == "" {
			return "n/a"
		}
		return s
	}
	return []string{
		fmt.Sprintf("%s  %d", p.Name, p.PID), "",
		"user      " + orNone(d.User),
		"folder    " + orNone(d.Folder),
		fmt.Sprintf("parent    %d", p.PPID),
		fmt.Sprintf("threads   %d", d.Threads),
		fmt.Sprintf("memory    %d MiB", p.RSS>>20),
		"command   " + orNone(d.Command), "",
		"any key goes back",
	}
}
