//go:build !linux

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package host

import "github.com/sebastienrousseau/dot-top/internal/collect"

// Collectors is empty where nothing can be measured yet.
func Collectors() []collect.Collector { return nil }
