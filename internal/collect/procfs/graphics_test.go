// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// at collects as if it were that many seconds after the first look.
func at(h *Hardware, seconds float64) collect.Sample {
	s := collect.Sample{Time: time.Unix(1000, 0).Add(time.Duration(seconds * float64(time.Second)))}
	temp, watts := h.graphics(context.Background(), &s)
	h.sensors(&s, temp, watts)
	return s
}

func none(t *testing.T, s collect.Sample, names ...string) {
	t.Helper()
	for _, name := range names {
		if v, ok := s.Value(name); ok {
			t.Errorf("%s = %v from nothing", name, v)
		}
	}
}

func TestIntelIsBusyWhenItIsNotIdle(t *testing.T) {
	for driver, parts := range map[string][2]string{
		"i915": {"sys/drm/card0/device/drm/card0/gt/gt0/rc6_residency_ms", "sys/drm/card0/device/drm/card0/gt/gt1/rc6_residency_ms"},
		"xe":   {"sys/drm/card0/device/tile0/gt0/gtidle/idle_residency_ms", "sys/drm/card0/device/tile0/gt1/gtidle/idle_residency_ms"},
	} {
		t.Run(driver, func(t *testing.T) {
			root := folder(t, map[string]string{parts[0]: "1000\n", parts[1]: "5000\n"})
			h := &Hardware{Sys: root + "/sys", Proc: root}
			none(t, at(h, 0), "gpu.busy", "gpu.mem", "gpu.power", "temp.gpu")
			put(t, root, map[string]string{parts[0]: "2500\n", parts[1]: "7000\n"})
			want(t, at(h, 2), "gpu.busy", 25)
			put(t, root, map[string]string{parts[0]: "9000\n", parts[1]: "9900\n"})
			want(t, at(h, 4), "gpu.busy", 0)
			put(t, root, map[string]string{parts[0]: "1\n", parts[1]: "2\n"})
			none(t, at(h, 6), "gpu.busy")
			none(t, at(h, 6), "gpu.busy")
			put(t, root, map[string]string{"sys/drm/card0/device/power/runtime_status": "suspended\n"})
			none(t, at(h, 8), "gpu.busy")
		})
	}
}

func TestIntelCountsItsEnergy(t *testing.T) {
	root := folder(t, map[string]string{
		"sys/hwmon/hwmon0/name": "xe\n", "sys/hwmon/hwmon0/energy2_input": "1000000\n", "sys/hwmon/hwmon0/temp2_input": "55000\n",
		"sys/hwmon/hwmon1/name": "i915\n", "sys/hwmon/hwmon1/energy1_input": "0\n", "sys/hwmon/hwmon1/temp1_input": "48000\n",
	})
	h := &Hardware{Sys: root + "/sys", Proc: root}
	first := at(h, 0)
	none(t, first, "gpu.power")
	want(t, first, "temp.gpu", 55)
	put(t, root, map[string]string{"sys/hwmon/hwmon0/energy2_input": "21000000\n", "sys/hwmon/hwmon1/energy1_input": "10000000\n"})
	want(t, at(h, 2), "gpu.power", 15)
	put(t, root, map[string]string{"sys/hwmon/hwmon0/energy2_input": "5\n", "sys/hwmon/hwmon1/energy1_input": "5\n"})
	none(t, at(h, 4), "gpu.power")
}

const nvidiaAt = "bus/pci/drivers/nvidia/0000:"

func TestNvidiaIsAskedSeldomAndOnlyAwake(t *testing.T) {
	root := folder(t, map[string]string{
		nvidiaAt + "01:00.0/power/runtime_status": "active\n",
		nvidiaAt + "02:00.0/power/runtime_status": "suspended\n",
		"bus/pci/drivers/nvidia/new_id":           "",
		"sys/drm/card1/device/gpu_busy_percent":   "7\n", "sys/drm/card1/device/mem_info_vram_used": "1\n",
		"sys/hwmon/hwmon3/name": "amdgpu\n", "sys/hwmon/hwmon3/temp1_input": "50000\n", "sys/hwmon/hwmon3/power1_average": "18000000\n",
	})
	var asked []string
	said, fail := "42, 1024, 71, 100.50\n", error(nil)
	h := &Hardware{Sys: root + "/sys", Proc: root, Nvidia: func(_ context.Context, cards string) ([]byte, error) {
		asked = append(asked, cards)
		return []byte(said), fail
	}}
	for _, seconds := range []float64{0, 3, 8.9} {
		s := at(h, seconds)
		for name, v := range map[string]float64{"gpu.busy": 42, "gpu.mem": 1 << 30, "temp.gpu": 71, "gpu.power": 118.5} {
			want(t, s, name, v)
		}
	}
	if len(asked) != 1 || asked[0] != "0000:01:00.0" {
		t.Errorf("asked %q", asked)
	}
	said = "3, [N/A], N/A, [Not Supported]\n"
	s := at(h, 9)
	want(t, s, "gpu.busy", 7)
	want(t, s, "temp.gpu", 50)
	want(t, s, "gpu.power", 18)
	put(t, root, map[string]string{nvidiaAt + "02:00.0/power/runtime_status": "active\n"})
	said, fail = "99, 1, 1, 1\n", errors.New("driver mismatch")
	want(t, at(h, 10), "gpu.busy", 7)
	if len(asked) != 3 || asked[2] != "0000:01:00.0,0000:02:00.0" {
		t.Errorf("a card that woke is asked at once: %q", asked)
	}
	put(t, root, map[string]string{
		nvidiaAt + "01:00.0/power/runtime_status": "suspended\n", nvidiaAt + "02:00.0/power/runtime_status": "suspended\n",
	})
	want(t, at(h, 30), "gpu.busy", 7)
	if len(asked) != 3 {
		t.Error("a card that sleeps was asked")
	}
}

func TestWhatNvidiaSaysIsRead(t *testing.T) {
	got := nvidiaCards("Unable to determine the device\n-5, 1, NaN, Inf\n1, 2, 3\n0, 0, 30, 8.25\n")
	wanted := []card{{-1, 1 << 20, -1, -1}, {0, 0, 30, 8.25}}
	if len(got) != 2 || got[0] != wanted[0] || got[1] != wanted[1] {
		t.Errorf("%+v", got)
	}
}

func TestTheToolIsRun(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if NvidiaTool() != nil {
		t.Error("a tool that is not installed")
	}
	script := "#!/bin/sh\necho \"$1, $2, $3\"\n"
	if err := os.WriteFile(filepath.Join(bin, "nvidia-smi"), []byte(script), 0o700); err != nil { // #nosec G306 -- a program
		t.Fatal(err)
	}
	said, err := NvidiaTool()(context.Background(), "0000:01:00.0")
	if err != nil || string(said) != "--id=0000:01:00.0, --query-gpu=utilization.gpu,memory.used,temperature.gpu,power.draw, --format=csv,noheader,nounits\n" {
		t.Errorf("%q, %v", said, err)
	}
}

func TestWhoCanTellTheWorkOfACard(t *testing.T) {
	ask := func(context.Context, string) ([]byte, error) { return nil, nil }
	for file, supported := range map[string]bool{
		"sys/drm/card0/device/gpu_busy_percent": true, "sys/drm/card0/gt/gt0/rc6_residency_ms": true,
		"sys/drm/card0/device/tile0/gt0/gtidle/idle_residency_ms": true, nvidiaAt + "01:00.0/vendor": true, "sys/x": false,
	} {
		h := &Hardware{Sys: folder(t, map[string]string{file: "1\n"}) + "/sys", Nvidia: ask}
		if c := h.graphicsCap(); c.Supported != supported || (c.Reason == "") != supported {
			t.Errorf("%s: %+v", file, c)
		}
	}
	h := &Hardware{Sys: folder(t, map[string]string{nvidiaAt + "01:00.0/vendor": "1\n"}) + "/sys"}
	if c := h.graphicsCap(); c.Supported || c.Reason != "nvidia-smi is not installed" {
		t.Errorf("%+v", c)
	}
}

// Zero is a value: an idle card uses no memory and draws no watts.
func TestNothingIsNotMissing(t *testing.T) {
	root := folder(t, map[string]string{
		"sys/drm/card0/device/gpu_busy_percent": "0\n", "sys/drm/card0/device/mem_info_vram_used": "0\n",
		"sys/drm/card1/device/gpu_busy_percent": "0\n", "sys/drm/card1/device/mem_info_vram_used": "9\n",
		"sys/hwmon/hwmon0/name": "amdgpu\n", "sys/hwmon/hwmon0/temp1_input": "0\n", "sys/hwmon/hwmon0/power1_average": "0\n",
		"sys/hwmon/hwmon1/name": "nvme\n", "sys/hwmon/hwmon1/temp1_input": "70000\n", "sys/hwmon/hwmon1/device/power/runtime_status": "suspended\n",
		"sys/hwmon/hwmon2/name": "xe\n", "sys/hwmon/hwmon2/energy1_input": "7\n",
	})
	h := &Hardware{Sys: root + "/sys", Proc: root}
	at(h, 0)
	s := at(h, 1)
	for _, name := range []string{"gpu.busy", "gpu.mem", "gpu.power", "temp.gpu"} {
		if v, ok := s.Value(name); !ok || v != 0 {
			t.Errorf("%s = %v, %v", name, v, ok)
		}
	}
	none(t, s, "temp.disk", "temp.cpu")
	if got := nvidiaCards("0, 0, 0, 0\n"); len(got) != 1 || got[0] != (card{}) {
		t.Errorf("%+v", got)
	}
}

func TestTheEnergyCounterOfTheProcessor(t *testing.T) {
	const energy = "sys/powercap/intel-rapl:0/energy_uj"
	for content, reason := range map[string]string{"5\n": "", "": "Linux lets only root read the energy counter"} {
		h := &Hardware{Sys: folder(t, map[string]string{energy: content}) + "/sys", Proc: t.TempDir()}
		c, ok := h.Caps().Lookup("cpu.power")
		if !ok || c.Supported != (reason == "") || c.Reason != reason {
			t.Errorf("%q: %+v", content, c)
		}
	}
	for text, wanted := range map[string]bool{
		"some avg10=0.00 x": true, "some avg10=100 x": true, "some avg10=101 x": false, "some avg10=-1 x": false, "some": false, "full avg10=1 x": false,
		"some avg10=2": true,
	} {
		if _, ok := waited(folder(t, map[string]string{"cpu": text}) + "/cpu"); ok != wanted {
			t.Errorf("%q: %v", text, ok)
		}
	}
}
