//go:build !unix

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import "os"

// notifyResize does nothing: Windows sends no such signal.
func notifyResize(chan<- os.Signal) {}
