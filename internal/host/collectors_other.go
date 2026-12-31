//go:build !linux && !darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import "github.com/sebastienrousseau/dot-top/internal/collect"

// Detail knows nothing yet.
func Detail(collect.Process) []string { return nil }

// Collectors is empty where nothing can be measured yet.
func Collectors() []collect.Collector { return nil }
