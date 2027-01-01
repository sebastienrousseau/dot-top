//go:build !unix

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package record

import "os"

// exclusive has nothing to do: nothing is measured on this system yet.
func exclusive(*os.File) error { return nil }
