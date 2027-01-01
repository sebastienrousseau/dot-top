// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package mac

import (
	"context"
	"errors"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

var errNoGraphics = errors.New("no graphics card here tells its work")

// Graphics collects the work of the busiest graphics card and the memory it
// uses. Temperatures and watts need root on macOS or an interface that Apple
// does not document: they are left out.
type Graphics struct{}

// Name implements collect.Collector.
func (*Graphics) Name() string { return "hw" }

// Interval implements collect.Collector.
func (*Graphics) Interval() time.Duration { return 3 * time.Second }

// Caps implements collect.Collector.
func (g *Graphics) Caps() collect.Capabilities {
	c := collect.Capability{Metric: "gpu.busy", Supported: true}
	if err := g.Collect(context.Background(), new(collect.Sample)); err != nil {
		c = collect.Capability{Metric: c.Metric, Reason: err.Error()}
	}
	return collect.Capabilities{c, {Metric: "temp.cpu", Reason: "macOS documents no way to read it"}}
}

// Collect implements collect.Collector.
func (*Graphics) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	r, err := devices()
	if err != nil {
		return err
	}
	found, busiest, used := false, uint64(0), uint64(0)
	err = r.each("IOAccelerator", r.performance, func(s uintptr) {
		if r.value(s, r.utilization) == 0 {
			return
		}
		if busy := r.count(s, r.utilization); !found || busy > busiest {
			found, busiest, used = true, busy, r.count(s, r.inUse)
		}
	})
	if err != nil {
		return err
	}
	if !found {
		return errNoGraphics
	}
	dst.Add("gpu.busy", "%", float64(min(busiest, 100)))
	if used > 0 {
		dst.Add("gpu.mem", "B", float64(used))
	}
	return nil
}
