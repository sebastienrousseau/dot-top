// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Memory measures memory and swap in use.
type Memory struct {
	Root string // "/proc"
	file reader
}

// Name implements collect.Collector.
func (*Memory) Name() string { return "mem" }

// Interval implements collect.Collector.
func (*Memory) Interval() time.Duration { return 2 * time.Second }

// Caps implements collect.Collector.
func (*Memory) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "mem.used", Supported: true}, {Metric: "swap.used", Supported: true}}
}

// Collect implements collect.Collector. Used is what programs cannot get:
// the total without MemAvailable, as free(1) counts it.
func (m *Memory) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	b, err := m.file.read(m.Root + "/meminfo")
	if err != nil {
		return err
	}
	var total, available, swap, swapFree uint64
	found := 0
	for len(b) > 0 {
		var row []byte
		row, b = line(b)
		key, rest := word(row)
		for _, want := range []struct {
			key string
			to  *uint64
		}{{"MemTotal:", &total}, {"MemAvailable:", &available}, {"SwapTotal:", &swap}, {"SwapFree:", &swapFree}} {
			if bytes.Equal(key, []byte(want.key)) {
				w, _ := word(rest)
				if n, ok := number(w); ok {
					*want.to = n
					found++
				}
			}
		}
	}
	if found != 4 || available > total || swapFree > swap {
		return errors.New("procfs: /proc/meminfo does not say how much memory is in use")
	}
	const kib = 1024
	dst.Add("mem.total", "B", float64(total*kib))
	dst.Add("mem.used", "B", float64((total-available)*kib))
	dst.Add("swap.total", "B", float64(swap*kib))
	dst.Add("swap.used", "B", float64((swap-swapFree)*kib))
	return nil
}
