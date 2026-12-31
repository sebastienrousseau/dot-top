// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package alert

import (
	"encoding/json"
	"fmt"
	"io"
)

// most is how long a document of spending may be.
const most = 1 << 20

// spending is agent/budget.v1, as "dot agent budget show --json" prints it.
type spending struct {
	Schema   string   `json:"schema"`
	Daily    money    `json:"daily"`
	Limit    *float64 `json:"session_limit_usd"`
	Sessions []struct {
		Agent string  `json:"agent"`
		Spent float64 `json:"spent_usd"`
		State string  `json:"state"`
	} `json:"sessions"`
}

type money struct {
	Limit *float64 `json:"limit_usd"`
	Spent *float64 `json:"spent_usd"`
	State string   `json:"state"`
}

// Spending tells which budgets of the AI policy are spent, or nearly. The
// policy decides what nearly is; a budget without a limit is never so.
func Spending(document io.Reader) ([]Alert, error) {
	var s spending
	if err := json.NewDecoder(io.LimitReader(document, most)).Decode(&s); err != nil {
		return nil, fmt.Errorf("budget: %w", err)
	}
	if s.Schema != "agent/budget.v1" {
		return nil, fmt.Errorf("budget: %q is not agent/budget.v1", s.Schema)
	}
	var out []Alert
	tell := func(what, state string, spent, limit *float64) {
		if spent == nil || limit == nil || (state != "spent" && state != "warning") {
			return
		}
		out = append(out, Alert{what, fmt.Sprintf("%s: $%.2f of $%.2f", what, *spent, *limit)})
	}
	tell("spent today", s.Daily.State, s.Daily.Spent, s.Daily.Limit)
	for i := range s.Sessions {
		one := &s.Sessions[i]
		tell("a session of "+one.Agent, one.State, &one.Spent, s.Limit)
	}
	return out, nil
}
