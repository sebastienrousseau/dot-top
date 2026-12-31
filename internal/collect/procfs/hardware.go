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
		has("gpu.busy", h.Sys+"/drm/card*/device/gpu_busy_percent", "no graphics driver here tells it (amdgpu does)"),
		has("temp.cpu", h.Sys+"/hwmon/hwmon*/temp1_input", "no sensors"),
		has("wait.cpu", h.Proc+"/pressure/cpu", "the kernel was built without PSI"),
		power,
	}
}

// Collect implements collect.Collector.
func (h *Hardware) Collect(_ context.Context, dst *collect.Sample) error {
	dst.Time = time.Now()
	h.graphics(dst)
	h.sensors(dst)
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

// graphics reads the busiest card. One that sleeps is left asleep: reading
// it would wake it and cost a laptop its battery.
func (h *Hardware) graphics(dst *collect.Sample) {
	cards, err := filepath.Glob(h.Sys + "/drm/card*/device/gpu_busy_percent")
	if err != nil {
		return
	}
	best, busiest := "", uint64(0)
	for _, c := range cards {
		dir := filepath.Dir(c)
		if asleep(dir) {
			continue
		}
		if v, ok := count(c); ok && (best == "" || v > busiest) {
			best, busiest = dir, v
		}
	}
	if best == "" {
		return
	}
	dst.Add("gpu.busy", "%", float64(busiest))
	if v, ok := count(best + "/mem_info_vram_used"); ok {
		dst.Add("gpu.mem", "B", float64(v))
	}
}

// sensors reads the hottest of each kind. The names are the drivers'.
func (h *Hardware) sensors(dst *collect.Sample) {
	kinds := map[string]string{
		"k10temp": "cpu", "zenpower": "cpu", "coretemp": "cpu", "cpu_thermal": "cpu",
		"amdgpu": "gpu", "nouveau": "gpu", "i915": "gpu", "xe": "gpu", "nvme": "disk", "drivetemp": "disk",
	}
	chips, err := filepath.Glob(h.Sys + "/hwmon/hwmon*")
	if err != nil {
		return
	}
	hottest := map[string]uint64{}
	for _, c := range chips {
		kind := kinds[word1(c+"/name")]
		if kind == "" || asleep(c+"/device") {
			continue
		}
		if v, ok := count(c + "/temp1_input"); ok {
			hottest[kind] = max(hottest[kind], v)
		}
		if v, ok := count(c + "/power1_average"); ok && kind == "gpu" {
			dst.Add("gpu.power", "W", float64(v)/1e6)
		}
	}
	for _, kind := range []string{"cpu", "gpu", "disk"} {
		if v, ok := hottest[kind]; ok {
			dst.Add("temp."+kind, "C", float64(v)/1e3)
		}
	}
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
