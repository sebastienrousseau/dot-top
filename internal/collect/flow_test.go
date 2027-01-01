// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package collect

import (
	"testing"
	"time"
)

func TestFlow(t *testing.T) {
	var f Flow
	at := time.Unix(100, 0)
	step := func(in, out uint64, after time.Duration) Sample {
		at = at.Add(after)
		s := Sample{Time: at}
		f.Add(&s, "in", "out", in, out)
		return s
	}
	if s := step(100, 50, 0); len(s.Metrics) != 0 {
		t.Errorf("one reading gave %v", s.Metrics)
	}
	s := step(300, 20, 2*time.Second)
	if v, ok := s.Value("in"); !ok || v != 100 {
		t.Errorf("in = %v (%v), want 100", v, ok)
	}
	if v, ok := s.Value("out"); ok {
		t.Errorf("a counter that went back gave %v", v)
	}
	if s := step(400, 40, 0); len(s.Metrics) != 0 {
		t.Errorf("no time passed, yet %v", s.Metrics)
	}
}
