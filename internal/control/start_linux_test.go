// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

import "github.com/sebastienrousseau/dot-top/internal/collect/procfs"

func startOf(pid int) (uint64, error) { return procfs.StartOf(proc, pid) }
