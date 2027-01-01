// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package screen

import (
	"fmt"
	"strings"
)

// sensor is a value of the hardware line: what stands before and after it.
type sensor struct {
	metric, label string
	format        func(float64) string
	alarmed       float64 // from here on it is worth a look; 0: never
}

func unit(u string) func(float64) string {
	return func(v float64) string { return fmt.Sprintf("%.0f%s", v, u) }
}

// sensors are in the order in which a narrow window drops them from the end.
var sensors = []sensor{
	{"temp.cpu", "cpu", unit("°"), 90},
	{"cpu.power", "", unit("W"), 0},
	{"gpu.busy", "gpu", percent, 0},
	{"temp.gpu", "", unit("°"), 90},
	{"gpu.power", "", unit("W"), 0},
	{"gpu.mem", "", bytesOf, 0},
	{"temp.disk", "disk", unit("°"), 75},
	{"wait.cpu", "waits cpu", percent, 20},
	{"wait.io", "io", percent, 20},
	{"wait.memory", "mem", percent, 5},
}

// hardware is one line of what the sensors tell, or none where there are none.
func (m *Model) hardware(width int) []string {
	var line strings.Builder
	used := 0
	for i := range sensors {
		s := &sensors[i]
		v, ok := m.values[s.metric]
		if !ok {
			continue
		}
		gap, text := s.text(v, used == 0)
		if used += len(gap) + len([]rune(text)); used > width {
			break
		}
		if s.alarmed > 0 && v >= s.alarmed {
			text = m.paint(alarm, text)
		}
		line.WriteString(gap + text)
	}
	if line.Len() == 0 {
		return nil
	}
	return []string{line.String()}
}

// text is a value with its label, and the gap before it: a wider one where
// another thing begins.
func (s *sensor) text(v float64, first bool) (gap, text string) {
	text = s.format(v)
	if s.label != "" {
		gap, text = " ", s.label+" "+text
	}
	if first {
		return "", text
	}
	return gap + " ", text
}
