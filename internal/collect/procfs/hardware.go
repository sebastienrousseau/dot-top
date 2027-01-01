// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Hardware collects what the sensors tell: the graphics card, temperatures,
// power, and how long programs waited for a resource. Computers differ, so
// each value is there or not; none at all is an error.
type Hardware struct {
	Sys  string // "/sys/class"
	Proc string // "/proc"
	// Nvidia asks the cards at these PCI addresses (AskNvidia); nil: no one.
	Nvidia func(ctx context.Context, cards string) ([]byte, error)

	cards  graphicsState
	energy uint64
	at     time.Time
}

// Name implements collect.Collector.
func (*Hardware) Name() string { return "hw" }

// Interval implements collect.Collector.
func (*Hardware) Interval() time.Duration { return 3 * time.Second }

// Caps implements collect.Collector.
func (h *Hardware) Caps() collect.Capabilities {
	has := func(metric, pattern, why string) collect.Capability {
		if found, err := filepath.Glob(pattern); err != nil || len(found) == 0 {
			return collect.Capability{Metric: metric, Reason: why}
		}
		return collect.Capability{Metric: metric, Supported: true}
	}
	power := has("cpu.power", h.Sys+"/powercap/intel-rapl:0/energy_uj", "the processor has no energy counter")
	if _, ok := count(h.Sys + "/powercap/intel-rapl:0/energy_uj"); power.Supported && !ok {
		power = collect.Capability{Metric: "cpu.power", Reason: "Linux lets only root read the energy counter"}
	}
	return collect.Capabilities{
		h.graphicsCap(),
		has("temp.cpu", h.Sys+"/hwmon/hwmon*/temp1_input", "no sensors"),
		has("wait.cpu", h.Proc+"/pressure/cpu", "the kernel was built without PSI"),
		power,
	}
}

// Collect implements collect.Collector.
func (h *Hardware) Collect(ctx context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	temp, watts := h.graphics(ctx, dst)
	h.sensors(dst, temp, watts)
	h.power(dst)
	for _, r := range []string{"cpu", "io", "memory"} {
		if v, ok := waited(h.Proc + "/pressure/" + r); ok {
			dst.Add("wait."+r, "%", v)
		}
	}
	if len(dst.Metrics) == 0 {
		return errors.New("no sensor here can be read")
	}
	return nil
}

// kinds are the drivers' names of what they measure.
var kinds = map[string]string{
	"k10temp": "cpu", "zenpower": "cpu", "coretemp": "cpu", "cpu_thermal": "cpu",
	"amdgpu": "gpu", "nouveau": "gpu", "i915": "gpu", "xe": "gpu", "nvme": "disk", "drivetemp": "disk",
}

// sensors tells the hottest of each kind, and what the graphics cards draw.
// gpu and watts are what the cards told already, or -1.
func (h *Hardware) sensors(dst *collect.Sample, gpu, watts float64) {
	hottest := map[string]float64{"cpu": -1, "gpu": gpu, "disk": -1}
	chips, err := filepath.Glob(h.Sys + "/hwmon/hwmon*")
	if err != nil {
		return
	}
	seen := map[string]counter{}
	for _, c := range chips {
		kind := kinds[word1(c+"/name")]
		if kind == "" || asleep(c+"/device") {
			continue
		}
		hottest[kind] = max(hottest[kind], degrees(c))
		if kind != "gpu" {
			continue
		}
		if w := h.draws(c, dst.Time, seen); w >= 0 {
			watts = max(watts, 0) + w
		}
	}
	h.cards.energy = seen
	if watts >= 0 {
		dst.Add("gpu.power", "W", watts)
	}
	for _, kind := range []string{"cpu", "gpu", "disk"} {
		if hottest[kind] >= 0 {
			dst.Add("temp."+kind, "C", hottest[kind])
		}
	}
}

// degrees reads a chip's temperature, or -1. Intel's xe begins at the second.
func degrees(chip string) float64 {
	for _, name := range []string{"/temp1_input", "/temp2_input"} {
		if v, ok := count(chip + name); ok {
			return float64(v) / 1e3
		}
	}
	return -1
}

func asleep(device string) bool {
	state := word1(device + "/power/runtime_status")
	return state == "suspended" || state == "suspending"
}

// power turns the processor's energy counter into watts. It starts again at
// some value: that step is left out.
func (h *Hardware) power(dst *collect.Sample) {
	now, ok := count(h.Sys + "/powercap/intel-rapl:0/energy_uj")
	if !ok {
		return
	}
	if s := dst.Time.Sub(h.at).Seconds(); !h.at.IsZero() && now >= h.energy && s > 0 {
		dst.Add("cpu.power", "W", float64(now-h.energy)/1e6/s)
	}
	h.energy, h.at = now, dst.Time
}

// waited returns the percent of the last ten seconds in which some program
// waited for the resource, from "some avg10=0.92 avg60=...".
func waited(name string) (percent float64, ok bool) {
	b, err := os.ReadFile(name) // #nosec G304 -- /proc/pressure, or a test's folder
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != "some" {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimPrefix(f[1], "avg10="), 64)
	return v, err == nil && v >= 0 && v <= 100
}

// count reads a file that holds one number.
func count(name string) (uint64, bool) { return number([]byte(word1(name))) }

// word1 reads the first word of a small file, or nothing.
func word1(name string) string {
	b, err := os.ReadFile(name) // #nosec G304 -- /sys, or a test's folder
	if err != nil {
		return ""
	}
	w, _ := word(b)
	return strings.TrimSpace(string(w))
}
