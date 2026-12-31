// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"os"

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
		&procfs.Processes{Root: proc, PageSize: uint64(os.Getpagesize()), Hz: 100}, // #nosec G115 -- a page size is positive
	}
}
