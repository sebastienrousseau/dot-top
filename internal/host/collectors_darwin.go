// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/collect/mac"
)

// Collectors returns what can be measured on macOS.
func Collectors() []collect.Collector {
	return []collect.Collector{
		new(mac.CPU), new(mac.Memory), new(mac.Disk), new(mac.Network),
		&mac.Processes{Folders: agentTools},
	}
}

// Detail returns lines about a process, or nil when it has ended.
func Detail(p collect.Process) []string {
	d, ok := mac.DetailOf(p.PID, p.Start)
	if !ok {
		return nil
	}
	return lines(p, d.User, d.Folder, d.Command, d.Threads)
}
