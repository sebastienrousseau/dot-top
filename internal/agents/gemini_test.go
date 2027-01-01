// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func answered(id string, minute, input, cached int) string {
	return fmt.Sprintf(`{"id":%q,"type":"gemini","timestamp":%q,"content":"secret","tokens":{"input":%d,"output":9,"cached":%d},"model":"g"}`+"\n",
		id, start.Add(time.Duration(minute)*time.Minute).Format(time.RFC3339), input, cached)
}

func TestGemini(t *testing.T) {
	begin := `{"sessionId":"x","kind":"main"}` + "\n" + answered("1", 0, 10000, 0)
	for name, c := range map[string]struct {
		then    string
		context int
		hit     float64
	}{
		"from the cache":     {answered("2", 1, 10000, 5000), 10000, 25},
		"written again":      {answered("1", 0, 10000, 0), 10000, 0},
		"a later miss":       {answered("2", 1, 10000, 8000) + answered("3", 2, 12000, 0), 12000, 25},
		"more than there is": {answered("2", 1, 10000, 90000), 10000, 50},
		"no request":         {`{"id":"2","type":"user","tokens":{"input":5}}` + "\n" + answered("3", 1, 0, 0) + `{"$set":{"tokens":1}}` + "\n" + `{"tokens"` + "\n", 10000, 0},
	} {
		tr := file(t, begin, c.then)
		tr.Tool = "gemini"
		if h := updated(t, tr); h.Model != "g" || h.Context != c.context || h.Hit != c.hit || h.Miss != "" {
			t.Errorf("%s: %+v, want %+v and no reason", name, h, c)
		}
	}
}

func TestIsGeminiReadsTheWholeID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat")
	for text, want := range map[string]bool{
		`{"sessionId":"12345678-a"}` + "\n": true,
		`{"sessionId":"12345678-b"}` + "\n": false,
		`{"sessionId":"12345678-a"}`:        false, // still being written
		"no JSON\n":                         false,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := IsGemini(path, "12345678-a"); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if IsGemini(path+"-none", "12345678-a") {
		t.Error("no file is no chat")
	}
}
