// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package control ends, suspends, resumes and slows a process that a person
// chose. It never acts on another process that got the same PID since.
package control

import "errors"

// Target is a process as it was shown: its PID and when it started.
type Target struct {
	PID   int
	Start uint64
}

// Action is what can be done to a process.
type Action int

// The actions.
const (
	End     Action = iota + 1 // ask it to end (SIGTERM)
	Force                     // end it at once (SIGKILL)
	Suspend                   // stop it for now (SIGSTOP)
	Resume                    // let it go on (SIGCONT)
	Slow                      // let others go first (nice 10)
)

// Errors that Do returns besides those of the system.
var (
	ErrGone        = errors.New("it has ended already")
	ErrProtected   = errors.New("dot-top does not touch itself or the first process")
	ErrUnsupported = errors.New("not built for this system yet")
)
