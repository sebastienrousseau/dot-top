//go:build !linux && !darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import (
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
)

// Apart is the time between the two readings that a rate needs.
const Apart = 250 * time.Millisecond

// Detail knows nothing yet.
func Detail(collect.Process) []string { return nil }

// Collectors is empty where nothing can be measured yet.
func Collectors() []collect.Collector { return nil }
