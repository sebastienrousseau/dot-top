// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"context"
	"testing"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

func TestHardware(t *testing.T) {
	root := folder(t, map[string]string{
		"sys/drm/card0/device/gpu_busy_percent": "99\n", "sys/drm/card0/device/power/runtime_status": "suspended\n",
		"sys/drm/card1/device/gpu_busy_percent": "12\n", "sys/drm/card1/device/power/runtime_status": "active\n",
		"sys/drm/card1/device/mem_info_vram_used": "1048576\n",
		"sys/hwmon/hwmon0/name":                   "k10temp\n", "sys/hwmon/hwmon0/temp1_input": "61500\n",
		"sys/hwmon/hwmon1/name": "nvme\n", "sys/hwmon/hwmon1/temp1_input": "40000\n",
		"sys/hwmon/hwmon2/name": "nvme\n", "sys/hwmon/hwmon2/temp1_input": "44000\n",
		"sys/hwmon/hwmon3/name": "amdgpu\n", "sys/hwmon/hwmon3/temp1_input": "50000\n", "sys/hwmon/hwmon3/power1_average": "18000000\n",
		"sys/hwmon/hwmon4/name": "other\n", "sys/hwmon/hwmon4/temp1_input": "99000\n",
		"sys/powercap/intel-rapl:0/energy_uj": "1000000\n",
		"proc/pressure/cpu":                   "some avg10=0.92 avg60=5.49 avg300=6.55 total=1\n",
		"proc/pressure/io":                    "some avg10=oops\n",
	})
	h := &Hardware{Sys: root + "/sys", Proc: root + "/proc"}
	first := collected(t, h)
	for name, v := range map[string]float64{
		"gpu.busy": 12, "gpu.mem": 1 << 20, "gpu.power": 18, "temp.cpu": 61.5, "temp.gpu": 50, "temp.disk": 44, "wait.cpu": 0.92,
	} {
		want(t, first, name, v)
	}
	for _, name := range []string{"cpu.power", "wait.io", "wait.memory"} {
		if v, ok := first.Value(name); ok {
			t.Errorf("%s = %v from nothing", name, v)
		}
	}
	put(t, root, map[string]string{"sys/powercap/intel-rapl:0/energy_uj": "3000000\n"})
	s := collected(t, h)
	want(t, s, "cpu.power", 2/s.Time.Sub(first.Time).Seconds())
	put(t, root, map[string]string{"sys/powercap/intel-rapl:0/energy_uj": "5\n"})
	if v, ok := collectedValue(t, h, "cpu.power"); ok {
		t.Errorf("a counter that began again gave %v W", v)
	}
}

func TestHardwareSaysWhatIsMissing(t *testing.T) {
	h := &Hardware{Sys: t.TempDir(), Proc: t.TempDir()}
	var s collect.Sample
	if err := h.Collect(context.Background(), &s); err == nil {
		t.Error("no sensor and no error")
	}
	for _, c := range h.Caps() {
		if c.Supported || c.Reason == "" {
			t.Errorf("%+v", c)
		}
	}
}
