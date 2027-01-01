// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package mac

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// CPU collects how busy the processor is, and the load.
type CPU struct {
	last  ticks
	cores []ticks
}

// ticks counts the time of a processor: user, system, idle, nice.
type ticks [4]uint32

// since is the busy share of the time since an earlier count, in percent.
// The difference is right also when a counter began again.
func (now ticks) since(last ticks) (busy float64, ok bool) {
	const idle = 2
	var all uint32
	for i := range now {
		all += now[i] - last[i]
	}
	if last == (ticks{}) || all == 0 {
		return 0, false
	}
	return 100 * float64(all-(now[idle]-last[idle])) / float64(all), true
}

// Name implements collect.Collector.
func (*CPU) Name() string { return "cpu" }

// Interval implements collect.Collector.
func (*CPU) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*CPU) Caps() collect.Capabilities {
	return collect.Capabilities{
		{Metric: "cpu.total", Supported: true}, {Metric: "cpu.core", Supported: true}, {Metric: "load.1", Supported: true},
	}
}

// Collect implements collect.Collector.
func (c *CPU) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	l, err := system()
	if err != nil {
		return err
	}
	const cpuLoad = 3 // HOST_CPU_LOAD_INFO
	var now ticks
	count := uint32(len(now))
	if code := l.statistics(l.host, cpuLoad, unsafe.Pointer(&now), &count); code != 0 { // #nosec G103 -- count is its size
		return failed("host_statistics", code)
	}
	if busy, ok := now.since(c.last); ok {
		dst.Add("cpu.total", "%", busy)
	}
	c.last = now
	if err := c.eachCore(l, dst); err != nil {
		return err
	}
	var load float64
	if l.loadavg(&load, 1) == 1 {
		dst.Add("load.1", "", load)
	}
	return nil
}

// eachCore adds how busy each core is. The kernel puts the list into memory
// of its own, which goes back to it.
func (c *CPU) eachCore(l *library, dst *collect.Sample) error {
	const cpuLoad = 2 // PROCESSOR_CPU_LOAD_INFO
	var cores, count uint32
	var info unsafe.Pointer
	if code := l.processors(l.host, cpuLoad, &cores, &info, &count); code != 0 {
		return failed("host_processor_info", code)
	}
	defer l.deallocate(l.self, info, uint64(count)*4)
	list := unsafe.Slice((*ticks)(info), count/4) // #nosec G103 -- the kernel says how long it is
	if len(c.cores) != len(list) {
		c.cores = make([]ticks, len(list))
	}
	for i, now := range list {
		if busy, ok := now.since(c.cores[i]); ok {
			dst.Add("cpu.core."+strconv.Itoa(i), "%", busy)
		}
	}
	copy(c.cores, list)
	return nil
}

// Memory collects what Activity Monitor calls memory used: what programs
// hold, what the system wired, and what it compressed. Files that are only
// kept in case they are read again do not count.
type Memory struct{}

// Name implements collect.Collector.
func (*Memory) Name() string { return "mem" }

// Interval implements collect.Collector.
func (*Memory) Interval() time.Duration { return 2 * time.Second }

// Caps implements collect.Collector.
func (*Memory) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "mem.used", Supported: true}, {Metric: "swap.used", Supported: true}}
}

// vmStatistics is struct vm_statistics64 of <mach/vm_statistics.h>.
type vmStatistics struct {
	free, active, inactive, wired                  uint32
	counts                                         [9]uint64
	purgeable, speculative                         uint32
	compressions                                   [4]uint64
	compressor, throttled, fileBacked, notFromFile uint32
	uncompressed                                   uint64
}

// Collect implements collect.Collector.
func (*Memory) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	l, err := system()
	if err != nil {
		return err
	}
	const vmInfo64 = 4 // HOST_VM_INFO64
	var v vmStatistics
	count := uint32(unsafe.Sizeof(v) / 4)
	if code := l.statistic64(l.host, vmInfo64, unsafe.Pointer(&v), &count); code != 0 { // #nosec G103 -- count is its size
		return failed("host_statistics64", code)
	}
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return err
	}
	pages := uint64(v.notFromFile) + uint64(v.wired) + uint64(v.compressor)
	used := (pages - min(pages, uint64(v.purgeable))) * l.pageSize
	dst.Add("mem.total", "B", float64(total))
	dst.Add("mem.used", "B", float64(min(used, total)))
	swap, err := unix.SysctlRaw("vm.swapusage") // struct xsw_usage: total, available, used
	if err != nil || len(swap) < 24 {
		return errors.Join(err, errors.New("mac: vm.swapusage is unknown"))
	}
	dst.Add("swap.total", "B", float64(u64(swap, 0)))
	dst.Add("swap.used", "B", float64(u64(swap, 16)))
	return nil
}

// Network collects the bytes in and out of the en interfaces: Ethernet and
// Wi-Fi. What goes through a VPN or a bridge goes through one of them too.
type Network struct{ flow collect.Flow }

// Name implements collect.Collector.
func (*Network) Name() string { return "net" }

// Interval implements collect.Collector.
func (*Network) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*Network) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "net.down", Supported: true}, {Metric: "net.up", Supported: true}}
}

// Collect implements collect.Collector.
func (n *Network) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	down, up, err := bytesMoved()
	if err != nil {
		return err
	}
	n.flow.Add(dst, "net.down", "net.up", down, up)
	return nil
}

func bytesMoved() (down, up uint64, err error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return 0, 0, err
	}
	counted := make(map[int]bool, len(interfaces))
	for _, i := range interfaces {
		counted[i.Index] = strings.HasPrefix(i.Name, "en")
	}
	b, err := unix.SysctlRaw("net.routetable", 0, 0, unix.NET_RT_IFLIST2, 0)
	if err != nil {
		return 0, 0, err
	}
	// struct if_msghdr2 of <net/if.h>: its length, type and interface, and
	// in its if_data64, 32 bytes on, ifi_ibytes and ifi_obytes.
	const kind, index, in, out, whole = 3, 12, 96, 104, 112
	for len(b) >= 4 {
		size := int(b[0]) | int(b[1])<<8
		if size < 4 || size > len(b) {
			break
		}
		if m := b[:size]; m[kind] == unix.RTM_IFINFO2 && size >= whole && counted[int(m[index])|int(m[index+1])<<8] {
			down += u64(m, in)
			up += u64(m, out)
		}
		b = b[size:]
	}
	return down, up, nil
}
