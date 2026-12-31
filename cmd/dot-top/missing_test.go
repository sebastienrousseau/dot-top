// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// broken cannot read; supported says whether the computer has what it reads.
type broken struct{ supported bool }

func (broken) Name() string            { return "hw" }
func (broken) Interval() time.Duration { return time.Second }
func (b broken) Caps() collect.Capabilities {
	return collect.Capabilities{{Metric: "gpu.busy", Supported: b.supported, Reason: "no card"}}
}
func (broken) Collect(context.Context, *collect.Sample) error { return errors.New("cannot read") }

func TestAComputerWithoutSensorsHasASnapshot(t *testing.T) {
	snap, err := sampled(context.Background(), []collect.Collector{broken{}}, 0)
	if err != nil || len(snap.Collectors) != 1 || snap.Collectors[0].Metrics == nil {
		t.Errorf("%v, %+v", err, snap)
	}
	if _, err := sampled(context.Background(), []collect.Collector{broken{supported: true}}, 0); err == nil {
		t.Error("a sensor that is there and cannot be read is no fault")
	}
}
