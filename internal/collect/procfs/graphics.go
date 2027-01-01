// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package procfs

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// nvidiaEvery is how often nvidia-smi runs: it costs far more than reading
// a file.
const nvidiaEvery = 9 * time.Second

// card is what one graphics card tells. A value it does not tell is -1.
type card struct{ busy, mem, temp, power float64 }

// counter is what a counter showed, and when.
type counter struct {
	n  uint64
	at time.Time
}

// graphicsState is what is kept from one collection to the next.
type graphicsState struct {
	idle    map[string]counter // milliseconds in which a part did nothing
	energy  map[string]counter // microjoules
	nvidia  []card
	askedAt time.Time
	asked   string
}

// NvidiaTool returns AskNvidia where nvidia-smi is installed, or nil.
func NvidiaTool() func(context.Context, string) ([]byte, error) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return nil
	}
	return AskNvidia
}

// AskNvidia runs nvidia-smi for the cards at these PCI addresses. It answers
// a line for each: percent, MiB, degrees, watts.
func AskNvidia(ctx context.Context, cards string) ([]byte, error) {
	ctx, done := context.WithTimeout(ctx, 2*time.Second)
	defer done()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--id="+cards, // #nosec G204 -- addresses from /sys
		"--query-gpu=utilization.gpu,memory.used,temperature.gpu,power.draw", "--format=csv,noheader,nounits")
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// graphics tells the busiest card, the hottest, and the watts of all. One
// that sleeps is left asleep: reading it would wake it and cost a laptop its
// battery.
func (h *Hardware) graphics(ctx context.Context, dst *collect.Sample) (hottest, watts float64) {
	cards := append(h.amd(), h.intel(dst.Time)...)
	cards = append(cards, h.nvidia(ctx, dst.Time)...)
	best := card{busy: -1}
	hottest, watts = -1, -1
	for _, c := range cards {
		if c.busy > best.busy {
			best = c
		}
		hottest = max(hottest, c.temp)
		if c.power >= 0 {
			watts = max(watts, 0) + c.power
		}
	}
	if best.busy >= 0 {
		dst.Add("gpu.busy", "%", best.busy)
		if best.mem >= 0 {
			dst.Add("gpu.mem", "B", best.mem)
		}
	}
	return hottest, watts
}

// awake lists the devices of a pattern that do not sleep.
func awake(pattern string) []string {
	found, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	var up []string
	for _, dir := range found {
		// A socket of a card (card1-HDMI-A-1) is listed beside it.
		if !strings.Contains(filepath.Base(filepath.Dir(dir)), "-") && !asleep(dir) {
			up = append(up, dir)
		}
	}
	return up
}

func (h *Hardware) amd() (cards []card) {
	for _, dir := range awake(h.Sys + "/drm/card*/device") {
		busy, ok := count(dir + "/gpu_busy_percent")
		if !ok {
			continue
		}
		c := card{busy: float64(busy), mem: -1, temp: -1, power: -1}
		if v, ok := count(dir + "/mem_info_vram_used"); ok {
			c.mem = float64(v)
		}
		cards = append(cards, c)
	}
	return cards
}

// intel turns the time a card was idle into the percent it was not. The
// driver i915 counts it in one place and xe in another; a card has a counter
// for each of its parts, and the busiest part speaks for it.
func (h *Hardware) intel(now time.Time) (cards []card) {
	seen := map[string]counter{}
	for _, dir := range awake(h.Sys + "/drm/card*/device") {
		c := card{busy: -1, mem: -1, temp: -1, power: -1}
		for _, pattern := range []string{"/drm/card*/gt/gt*/rc6_residency_ms", "/tile*/gt*/gtidle/idle_residency_ms"} {
			parts, err := filepath.Glob(dir + pattern)
			if err != nil {
				continue
			}
			for _, p := range parts {
				c.busy = max(c.busy, h.notIdle(p, now, seen))
			}
		}
		if c.busy >= 0 {
			cards = append(cards, c)
		}
	}
	h.cards.idle = seen
	return cards
}

// notIdle is the percent of the time since the last look in which the part
// worked, or -1 at the first look and where the counter began again.
func (h *Hardware) notIdle(name string, now time.Time, seen map[string]counter) float64 {
	ms, ok := count(name)
	if !ok {
		return -1
	}
	seen[name] = counter{ms, now}
	last, known := h.cards.idle[name]
	passed := float64(now.Sub(last.at).Milliseconds())
	if !known || ms < last.n || passed <= 0 {
		return -1
	}
	return min(max(100*(1-float64(ms-last.n)/passed), 0), 100)
}

// draws is the watts of a card: amdgpu tells them, and Intel's drivers count
// the energy, xe that of the whole card first. It is -1 where nothing is told.
func (h *Hardware) draws(chip string, now time.Time, seen map[string]counter) float64 {
	if v, ok := count(chip + "/power1_average"); ok {
		return float64(v) / 1e6
	}
	for _, name := range []string{chip + "/energy1_input", chip + "/energy2_input"} {
		v, ok := count(name)
		if !ok {
			continue
		}
		seen[name] = counter{v, now}
		last, known := h.cards.energy[name]
		if s := now.Sub(last.at).Seconds(); known && v >= last.n && s > 0 {
			return float64(v-last.n) / 1e6 / s
		}
		return -1
	}
	return -1
}

// graphicsCap says whether the work of a card can be told here.
func (h *Hardware) graphicsCap() collect.Capability {
	const metric = "gpu.busy"
	for _, pattern := range []string{
		"/drm/card*/device/gpu_busy_percent", "/drm/card*/gt/gt*/rc6_residency_ms",
		"/drm/card*/device/tile*/gt*/gtidle/idle_residency_ms",
	} {
		if found, err := filepath.Glob(h.Sys + pattern); err == nil && len(found) > 0 {
			return collect.Capability{Metric: metric, Supported: true}
		}
	}
	if found, err := filepath.Glob(h.nvidiaDevices()); err != nil || len(found) == 0 {
		return collect.Capability{Metric: metric, Reason: "no graphics driver here tells it (amdgpu, i915, xe and nvidia do)"}
	}
	if h.Nvidia == nil {
		return collect.Capability{Metric: metric, Reason: "nvidia-smi is not installed"}
	}
	return collect.Capability{Metric: metric, Supported: true}
}

func (h *Hardware) nvidiaDevices() string {
	return filepath.Dir(h.Sys) + "/bus/pci/drivers/nvidia/*:*:*"
}

// nvidia asks the cards that are awake, and in between tells what they said.
func (h *Hardware) nvidia(ctx context.Context, now time.Time) []card {
	up := awake(h.nvidiaDevices())
	ids := make([]string, 0, len(up))
	for _, dir := range up {
		ids = append(ids, filepath.Base(dir))
	}
	if h.Nvidia == nil || len(ids) == 0 {
		h.cards.nvidia, h.cards.asked = nil, ""
		return nil
	}
	list := strings.Join(ids, ",")
	if list == h.cards.asked && now.Sub(h.cards.askedAt) < nvidiaEvery {
		return h.cards.nvidia
	}
	h.cards.asked, h.cards.askedAt = list, now
	said, err := h.Nvidia(ctx, list)
	if err != nil {
		said = nil
	}
	h.cards.nvidia = nvidiaCards(string(said))
	return h.cards.nvidia
}

// nvidiaCards reads the lines of nvidia-smi. What a card does not tell is
// not a number there.
func nvidiaCards(said string) (cards []card) {
	for _, line := range strings.Split(said, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 4 {
			continue
		}
		var v [4]float64
		for i := range f {
			n, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
			if err != nil || !(n >= 0 && n < 1e9) {
				n = -1
			}
			v[i] = n
		}
		if v[1] >= 0 {
			v[1] *= 1 << 20
		}
		cards = append(cards, card{busy: v[0], mem: v[1], temp: v[2], power: v[3]})
	}
	return cards
}
