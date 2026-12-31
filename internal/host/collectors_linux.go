// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"os"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/collect/procfs"
)

// Apart is the time between the two readings that a rate needs.
const Apart = 250 * time.Millisecond

// Collectors returns what can be measured on Linux.
func Collectors() []collect.Collector {
	const proc = "/proc"
	return []collect.Collector{
		&procfs.CPU{Root: proc},
		&procfs.Memory{Root: proc},
		&procfs.Disk{Root: proc, Sys: "/sys/block"},
		&procfs.Network{Root: proc},
		&procfs.Hardware{Sys: "/sys/class", Proc: proc, Nvidia: procfs.NvidiaTool()},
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
	return lines(p, d.User, d.Folder, d.Command, d.Threads)
}
