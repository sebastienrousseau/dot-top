// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// CPU measures how busy the processors are, all together and each one.
type CPU struct {
	Root string // "/proc"
	file reader
	last []ticks // [0] is the total, [n+1] is core n
	name []string
}

// ticks is the time a processor spent since the start, in clock ticks.
type ticks struct{ busy, all uint64 }

// Name implements collect.Collector.
func (*CPU) Name() string { return "cpu" }

// Interval implements collect.Collector.
func (*CPU) Interval() time.Duration { return time.Second }

// Caps implements collect.Collector.
func (*CPU) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "cpu.total", Supported: true}, {Metric: "cpu.core", Supported: true}, {Metric: "load.1", Supported: true}}
}

// Collect implements collect.Collector.
func (c *CPU) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	b, err := c.file.read(c.Root + "/stat")
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		var row []byte
		row, b = line(b)
		if !bytes.HasPrefix(row, []byte("cpu")) {
			break
		}
		now, ok := parseTicks(row)
		if !ok {
			return errors.New("procfs: a cpu line of /proc/stat is not numbers")
		}
		c.add(i, now, dst)
	}
	if b, err = c.file.read(c.Root + "/loadavg"); err != nil {
		return err
	}
	w, _ := word(b)
	load, err := strconv.ParseFloat(string(w), 64)
	if err != nil {
		return err
	}
	dst.Add("load.1", "", load)
	return nil
}

// add compares line i with the one before it.
func (c *CPU) add(i int, now ticks, dst *collect.Sample) {
	if i == len(c.last) {
		name := "cpu.total"
		if i > 0 {
			name = "cpu.core." + strconv.Itoa(i-1)
		}
		c.last, c.name = append(c.last, now), append(c.name, name)
		return
	}
	before := c.last[i]
	c.last[i] = now
	if now.all > before.all && now.busy >= before.busy {
		dst.Add(c.name[i], "%", 100*float64(now.busy-before.busy)/float64(now.all-before.all))
	}
}

// parseTicks reads "cpuN user nice system idle iowait irq softirq steal":
// what follows is in user and nice already.
func parseTicks(row []byte) (ticks, bool) {
	var f [8]uint64
	if !numbers(skip(row, 1), f[:]) {
		return ticks{}, false
	}
	var t ticks
	for _, v := range f {
		t.all += v
	}
	t.busy = t.all - f[3] - f[4]
	return t, true
}
