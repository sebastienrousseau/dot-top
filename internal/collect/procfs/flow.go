// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"bytes"
	"context"
	"os"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// flow turns two counters into rates: bytes in and out since the last Sample.
type flow struct {
	in, out uint64
	at      time.Time
}

func (f *flow) add(dst *collect.Sample, inName, outName string, in, out uint64) {
	if !f.at.IsZero() {
		if v, ok := rate(f.in, in, dst.Time.Sub(f.at)); ok {
			dst.Add(inName, "B/s", v)
		}
		if v, ok := rate(f.out, out, dst.Time.Sub(f.at)); ok {
			dst.Add(outName, "B/s", v)
		}
	}
	f.in, f.out, f.at = in, out, dst.Time
}

// Network measures what all interfaces but the loopback receive and send.
type Network struct {
	Root string // "/proc"
	file reader
	flow flow
}

// Name implements collect.Collector.
func (*Network) Name() string { return "net" }

// Interval implements collect.Collector.
func (*Network) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*Network) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "net.down", Supported: true}, {Metric: "net.up", Supported: true}}
}

// virtual says whether an interface only passes on what a real one carries:
// its bytes would count twice.
func virtual(name []byte) bool {
	for _, p := range []string{"lo", "veth", "br-", "docker", "podman", "virbr", "tun", "tap", "wg", "tailscale"} {
		if bytes.HasPrefix(name, []byte(p)) {
			return true
		}
	}
	return false
}

// Collect implements collect.Collector.
func (n *Network) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	b, err := n.file.read(n.Root + "/net/dev")
	if err != nil {
		return err
	}
	var down, up uint64
	for len(b) > 0 {
		var row []byte
		row, b = line(b)
		name, counts, ok := bytes.Cut(row, []byte{':'})
		if name = bytes.TrimSpace(name); !ok || virtual(name) {
			continue
		}
		var f [9]uint64
		if numbers(counts, f[:]) {
			down += f[0]
			up += f[8]
		}
	}
	n.flow.add(dst, "net.down", "net.up", down, up)
	return nil
}

// Disk measures what the disks read and write.
type Disk struct {
	Root string // "/proc"
	Sys  string // "/sys/block": it names whole disks, not their partitions
	file reader
	flow flow
}

// Name implements collect.Collector.
func (*Disk) Name() string { return "disk" }

// Interval implements collect.Collector.
func (*Disk) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*Disk) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "disk.read", Supported: true}, {Metric: "disk.write", Supported: true}}
}

// Collect implements collect.Collector.
func (d *Disk) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	disks, err := d.disks()
	if err != nil {
		return err
	}
	b, err := d.file.read(d.Root + "/diskstats")
	if err != nil {
		return err
	}
	const sector = 512 // of these counters, whatever the disk's own is
	var read, written uint64
	for len(b) > 0 {
		var row []byte
		row, b = line(b)
		name, counts := word(skip(row, 2))
		var f [7]uint64
		if disks[string(name)] && numbers(counts, f[:]) {
			read += f[2] * sector
			written += f[6] * sector
		}
	}
	d.flow.add(dst, "disk.read", "disk.write", read, written)
	return nil
}

// disks names the real disks: one in memory, or on top of others, would
// count again what it passes on.
func (d *Disk) disks() (map[string]bool, error) {
	entries, err := os.ReadDir(d.Sys)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		n := []byte(e.Name())
		stacked := false
		for _, p := range []string{"loop", "ram", "zram", "dm-", "md"} {
			stacked = stacked || bytes.HasPrefix(n, []byte(p))
		}
		names[e.Name()] = !stacked
	}
	return names, nil
}
