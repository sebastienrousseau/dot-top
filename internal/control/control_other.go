//go:build !linux && !darwin

// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package control

// Do does nothing on a system where the process cannot be told for certain.
func Do(Target, Action) error { return ErrUnsupported }
