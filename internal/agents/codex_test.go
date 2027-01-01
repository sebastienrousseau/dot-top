// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package agents

import (
	"fmt"
	"testing"
	"time"
)

func counted(minute, total, input, cached int) string {
	return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":%d},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":%d}}}}`+"\n",
		start.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339), total, input, cached)
}

func with(model string) string {
	return fmt.Sprintf(`{"type":"turn_context","payload":{"model":%q,"text":"secret"}}`+"\n", model)
}

func TestCodex(t *testing.T) {
	const shrunk = `{"type":"compacted","payload":{"message":"secret"}}` + "\n"
	begin := with("a") + counted(0, 10, 20000, 0)
	for name, c := range map[string]struct {
		then, miss string
		context    int
		hit        float64
	}{
		"from the cache": {counted(1, 20, 20000, 20000), "", 20000, 50},
		"said twice":     {counted(1, 10, 20000, 0), "", 20000, 0},
		"no usage yet":   {`{"type":"event_msg","payload":{"type":"token_count","info":null}}` + "\n", "", 20000, 0},
		"another model":  {with("b") + counted(1, 20, 20000, 0), "another model", 20000, 0},
		"compacted":      {shrunk + counted(1, 20, 5000, 0), "compacted", 5000, 0},
		"long idle":      {counted(30, 20, 20000, 0), "idle 30m0s", 20000, 0},
		"none of these":  {counted(1, 20, 20000, 0), "the prompt changed", 20000, 0},
	} {
		tr := file(t, begin, c.then)
		tr.Tool = "codex"
		if h := updated(t, tr); h.Miss != c.miss || h.Model != map[bool]string{true: "b", false: "a"}[name == "another model"] || h.Context != c.context || h.Hit != c.hit {
			t.Errorf("%s: %+v, want %+v", name, h, c)
		}
	}
}
