// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package collect

import "time"

// Flow turns two counters that only grow, such as the bytes in and out of a
// device, into rates.
type Flow struct {
	in, out uint64
	at      time.Time
}

// Add adds the two rates since the last call. The first call only
// remembers, and a counter that went back measures nothing: a device was
// replaced.
func (f *Flow) Add(dst *Sample, inName, outName string, in, out uint64) {
	if !f.at.IsZero() {
		if v, ok := rate(f.in, in, dst.Time.Sub(f.at)); ok {
			dst.Add(inName, "B/s", v)
		}
		if v, ok := rate(f.out, out, dst.Time.Sub(f.at)); ok {
			dst.Add(outName, "B/s", v)
		}
	}
	f.in, f.out, f.at = in, out, dst.Time
}

func rate(before, now uint64, elapsed time.Duration) (perSecond float64, ok bool) {
	if elapsed <= 0 || now < before {
		return 0, false
	}
	return float64(now-before) / elapsed.Seconds(), true
}
