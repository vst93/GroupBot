//go:build linux

package pirpc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only generated fixture settings are changed, before launching Pi. The harness
// itself still has no model/context/compaction overrides or history assembler.
func compactionFixture(t *testing.T) (Spec, *providerFixture, string) {
	t.Helper()
	spec, f, agent := fixture(t)
	path := filepath.Join(agent, "settings.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	settings["compaction"] = map[string]any{"enabled": true, "keepRecentTokens": 20, "reserveTokens": 16384}
	body, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, string(body))
	return spec, f, agent
}

func sessionBytes(t *testing.T, spec Spec) []byte {
	t.Helper()
	body, err := os.ReadFile(spec.SessionFile)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func sessionEntries(t *testing.T, spec Spec, kind string) []Record {
	t.Helper()
	var entries []Record
	for _, line := range bytes.Split(bytes.TrimSpace(sessionBytes(t, spec)), []byte{'\n'}) {
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		if r.String("type") == kind {
			entries = append(entries, r)
		}
	}
	return entries
}

func usageNotes(t *testing.T, c *Client, mark int) []map[string]any {
	t.Helper()
	var notes []map[string]any
	for _, r := range c.Records()[mark:] {
		if r.String("type") == "extension_error" {
			t.Fatal("diagnostic extension error")
		}
		if r.String("method") != "notify" {
			continue
		}
		var note map[string]any
		if json.Unmarshal([]byte(r.String("message")), &note) == nil && note["probe"] == "usage" {
			notes = append(notes, note)
		}
	}
	return notes
}

func seedCompaction(t *testing.T, c *Client) {
	t.Helper()
	prompt(t, c, "old-native-only-marker "+strings.Repeat("old context ", 40))
	prompt(t, c, "recent-native-only-marker "+strings.Repeat("retained context ", 20))
}

func requireEventOrder(t *testing.T, c *Client, mark int, kinds []string) {
	t.Helper()
	i := 0
	for _, r := range c.Records()[mark:] {
		if i < len(kinds) && r.String("type") == kinds[i] {
			i++
		}
	}
	if i != len(kinds) {
		t.Fatalf("native event ordering missing %v", kinds[i:])
	}
}

func TestNativeUsageObservation(t *testing.T) {
	for _, tc := range []struct {
		name, usage                             string
		missing                                 bool
		prompt, output, total, cached, uncached any
	}{
		{"reported", "", false, float64(24), float64(3), float64(27), float64(8), float64(16)},
		{"omitted", "", true, nil, nil, nil, nil, nil},
		{"zero", `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}`, false, float64(0), float64(0), float64(0), float64(0), float64(0)},
		{"partial", `{"completion_tokens":3,"private":"must-not-leak"}`, false, nil, float64(3), nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, f, _ := fixture(t)
			f.noUsage, f.usageJSON = tc.missing, tc.usage
			c := start(t, spec)
			prompt(t, c, "usage provenance fixture")
			notes := usageNotes(t, c, 0)
			if tc.missing {
				if len(notes) != 0 {
					t.Fatal("invented usage receipt")
				}
			} else {
				if len(notes) != 1 {
					t.Fatalf("usage receipts=%d", len(notes))
				}
				n := notes[0]
				if n["promptTokens"] != tc.prompt || n["outputTokens"] != tc.output || n["totalTokens"] != tc.total || n["cacheReadTokens"] != tc.cached || n["uncachedInputTokens"] != tc.uncached || n["actualCostUSD"] != nil || n["cacheWriteTokens"] != nil {
					t.Fatalf("unexpected whitelisted observation: %v", n)
				}
				encoded, _ := json.Marshal(n)
				if strings.Contains(string(encoded), "must-not-leak") {
					t.Fatal("arbitrary usage field escaped")
				}
			}
			if tc.missing || tc.name == "zero" {
				stats := call(t, c, "get_session_stats", nil)
				var normalized struct {
					Tokens map[string]int `json:"tokens"`
				}
				if err := json.Unmarshal(stats["data"], &normalized); err != nil || len(normalized.Tokens) == 0 {
					t.Fatal("native counters missing")
				}
				for _, value := range normalized.Tokens {
					if value != 0 {
						t.Fatal("expected indistinguishable native zero counters")
					}
				}
			}
			t.Logf("parsed OpenAI-compatible usage: case=%s receipts=%d; absent fields/cost UNKNOWN; no billing claim", tc.name, len(notes))
		})
	}
}

func TestNativeManualCompactionAndRestart(t *testing.T) {
	spec, f, agent := compactionFixture(t)
	beforeConfig := configHashes(t, agent)
	c := start(t, spec)
	seedCompaction(t, c)
	before := sessionBytes(t, spec)
	mark := c.Mark()
	result := call(t, c, "compact", nil)
	end := waitType(t, c, mark, "compaction_end")
	if end.String("reason") != "manual" || end.Bool("aborted") || end.Bool("willRetry") || len(end["result"]) == 0 || !strings.Contains(string(result["data"]), "fixture native summary marker") {
		t.Fatal("manual compaction did not succeed")
	}
	entries := sessionEntries(t, spec, "compaction")
	if len(entries) != 1 || entries[0].Bool("fromHook") || entries[0].String("firstKeptEntryId") == "" || !bytes.HasPrefix(sessionBytes(t, spec), before) {
		t.Fatal("native append-only compaction missing or old history rewritten")
	}
	if f.count() != 3 {
		t.Fatalf("summary requests expected one; total=%d", f.count())
	}
	// Do not assume summary hooks are covered merely because assistant hooks are.
	notes := usageNotes(t, c, mark)
	stats := call(t, c, "get_session_stats", nil)
	var usage struct {
		Tokens map[string]int `json:"tokens"`
	}
	if err := json.Unmarshal(stats["data"], &usage); err != nil {
		t.Fatal(err)
	}
	if usage.Tokens["output"] != 9 {
		t.Fatalf("summary normalized usage not included: %v", usage.Tokens)
	}
	// This pins an observed 1.7.0 gap. If native coverage changes, re-audit it.
	if len(notes) != 0 {
		t.Fatalf("summary raw hook coverage changed: receipts=%d; re-audit", len(notes))
	}
	id := sessionEntries(t, spec, "session")[0].String("id")
	c.Close()
	spec.Create = false
	resumed := start(t, spec)
	if f.count() != 3 || sessionEntries(t, spec, "session")[0].String("id") != id {
		t.Fatal("resume changed identity or replayed work")
	}
	prompt(t, resumed, "after-compaction-restart-marker")
	f.mu.Lock()
	last, _ := json.Marshal(f.requests[len(f.requests)-1]["messages"])
	f.mu.Unlock()
	for _, marker := range []string{"fixture native summary marker", "recent-native-only-marker", "after-compaction-restart-marker"} {
		if strings.Count(string(last), marker) != 1 {
			t.Fatalf("missing/duplicate native projection marker %q", marker)
		}
	}
	if strings.Contains(string(last), "old-native-only-marker") {
		t.Fatal("summarized history replayed into request")
	}
	if !bytes.Contains(sessionBytes(t, spec), []byte("old-native-only-marker")) || configHashes(t, agent) != beforeConfig {
		t.Fatal("raw history/config changed")
	}
	t.Log("native manual compaction appended once; raw history retained; restart reuses ID and native summary+kept tail without replay; summary usage counted in totals, but raw usage hook has ZERO receipts (coverage gap)")
}

func TestNativeThresholdCompaction(t *testing.T) {
	spec, f, agent := compactionFixture(t)
	before := configHashes(t, agent)
	c := start(t, spec)
	prompt(t, c, "old-native-only-marker "+strings.Repeat("old context ", 40))
	f.mu.Lock()
	f.usageJSON = `{"prompt_tokens":120000,"completion_tokens":3,"total_tokens":120003}`
	f.mu.Unlock()
	mark := c.Mark() // The final response itself can trigger compaction before settled.
	prompt(t, c, "recent-native-only-marker "+strings.Repeat("retained context ", 20))
	end := waitType(t, c, mark, "compaction_end")
	if end.String("reason") != "threshold" || end.Bool("aborted") || end.Bool("willRetry") || len(end["result"]) == 0 || len(sessionEntries(t, spec, "compaction")) != 1 || f.count() != 3 {
		t.Fatalf("threshold compaction failed: requests=%d", f.count())
	}
	requireEventOrder(t, c, mark, []string{"agent_end", "compaction_start", "compaction_end", "agent_settled"})
	f.mu.Lock()
	f.usageJSON = ""
	f.mu.Unlock()
	prompt(t, c, "after automatic compaction")
	if f.count() != 4 || len(sessionEntries(t, spec, "compaction")) != 1 {
		t.Fatal("stale pre-compaction usage retriggered summary")
	}
	if configHashes(t, agent) != before {
		t.Fatal("native compaction modified settings")
	}
	t.Log("synthetic usage triggers native threshold compaction AFTER agent_end and BEFORE agent_settled; no retry; next explicit prompt does not recompact stale usage")
}

func TestNativeOverflowRecovery(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "summary-success"
		if fail {
			name = "summary-failure"
		}
		t.Run(name, func(t *testing.T) {
			spec, f, _ := compactionFixture(t)
			c := start(t, spec)
			seedCompaction(t, c)
			f.mu.Lock()
			f.overflows = 1
			if fail {
				f.summaryFailures = 1
			}
			f.mu.Unlock()
			mark := c.Mark()
			prompt(t, c, "overflow-request-marker "+strings.Repeat("overflow context ", 20))
			end := waitType(t, c, mark, "compaction_end")
			if end.String("reason") != "overflow" || end.Bool("aborted") {
				t.Fatal("overflow recovery did not compact")
			}
			compactions := sessionEntries(t, spec, "compaction")
			edits := sessionEntries(t, spec, "context_edit")
			failedID := ""
			for _, entry := range sessionEntries(t, spec, "message") {
				var message Record
				if err := json.Unmarshal(entry["message"], &message); err != nil {
					t.Fatal(err)
				}
				if message.String("role") == "assistant" && message.String("stopReason") == "error" && strings.Contains(message.String("errorMessage"), "maximum context length exceeded") {
					failedID = entry.String("id")
				}
			}
			omitted := false
			for _, edit := range edits {
				if edit.String("targetId") == failedID && string(edit["replacement"]) == "null" {
					omitted = true
				}
			}
			if failedID == "" || !omitted {
				t.Fatal("raw failed attempt or native omission of that attempt missing")
			}
			ends := 0
			for _, r := range c.Records()[mark:] {
				if r.String("type") == "agent_end" {
					ends++
				}
			}
			if fail {
				if len(compactions) != 0 || end.Bool("willRetry") || end.String("errorMessage") == "" || f.count() != 4 || ends != 1 {
					t.Fatalf("failed summary retried or claimed success: requests=%d ends=%d", f.count(), ends)
				}
			} else {
				// Native recovery splits the over-budget user span: history + prefix
				// are two separate summary calls, not one call inferred from one entry.
				if len(compactions) != 1 || !end.Bool("willRetry") || f.count() != 6 || ends != 2 {
					t.Fatalf("overflow retry lifecycle: requests=%d ends=%d", f.count(), ends)
				}
				f.mu.Lock()
				for _, i := range []int{3, 4} {
					messages := f.requests[i]["messages"].([]any)
					first, _ := json.Marshal(messages[0])
					if !strings.Contains(string(first), "context summarization assistant") {
						f.mu.Unlock()
						t.Fatal("extra request was not a native summary")
					}
				}
				f.mu.Unlock()
				var result struct {
					Usage struct {
						Output int `json:"output"`
					} `json:"usage"`
				}
				if err := json.Unmarshal(end["result"], &result); err != nil || result.Usage.Output != 6 {
					t.Fatal("two summary usages not combined")
				}
				requireEventOrder(t, c, mark, []string{"agent_end", "compaction_start", "compaction_end", "agent_start", "agent_end", "agent_settled"})
			}
			count := f.count()
			c.Close()
			spec.Create = false
			resumed := start(t, spec)
			projection := call(t, resumed, "get_messages", nil)
			if strings.Contains(string(projection["data"]), "maximum context length exceeded") {
				t.Fatal("failed attempt still present in restored native projection")
			}
			if f.count() != count {
				t.Fatal("reopen replayed overflow work")
			}
			t.Logf("native overflow %s: requests=%d agent_end=%d; omitted attempt retained as raw entries; restart has zero automatic replay", name, count, ends)
		})
	}
}

func TestNativeCancelManualCompaction(t *testing.T) {
	spec, f, _ := compactionFixture(t)
	c := start(t, spec)
	seedCompaction(t, c)
	before := sessionBytes(t, spec)
	entered := f.block()
	mark := c.Mark()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Call(ctx, "compact", nil); done <- err }()
	f.await(t, entered)
	if err := c.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("aborted compaction claimed success")
	}
	end := waitType(t, c, mark, "compaction_end")
	if !end.Bool("aborted") || len(sessionEntries(t, spec, "compaction")) != 0 || !bytes.Equal(before, sessionBytes(t, spec)) || f.count() != 3 {
		t.Fatal("cancellation changed history or continued summary")
	}
	c.Close()
	spec.Create = false
	resumed := start(t, spec)
	if f.count() != 3 {
		t.Fatal("restart retried summary")
	}
	prompt(t, resumed, "after cancelled summary")
	t.Log("clear_queue+abort cancels manual native summary; no compaction entry or rewrite; reopen does not retry, next explicit prompt works")
}

func TestNativeSummaryMissingUsage(t *testing.T) {
	spec, f, _ := compactionFixture(t)
	c := start(t, spec)
	seedCompaction(t, c)
	f.mu.Lock()
	f.noUsage = true
	f.mu.Unlock()
	mark := c.Mark()
	result := call(t, c, "compact", nil)
	var summary struct {
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(result["data"], &summary); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"input", "output", "cacheRead", "cacheWrite", "totalTokens"} {
		if summary.Usage[key] != float64(0) {
			t.Fatal("expected present normalized zero for summary " + key)
		}
	}
	if len(usageNotes(t, c, mark)) != 0 || f.count() != 3 {
		t.Fatal("missing summary usage behavior changed; re-audit source coverage")
	}
	t.Log("provider omitted summary usage; native result normalizes to zero and raw hook emits no receipt; UNKNOWN summary cost, same hook gap as reported usage")
}

func TestNativeCrashDuringCompaction(t *testing.T) {
	spec, f, _ := compactionFixture(t)
	c := start(t, spec)
	seedCompaction(t, c)
	before := sessionBytes(t, spec)
	entered := f.block()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Call(ctx, "compact", nil); done <- err }()
	f.await(t, entered)
	c.Kill()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatal("crashed summary must have unresolved outcome")
	}
	c.Close()
	if !bytes.Equal(before, sessionBytes(t, spec)) {
		t.Fatal("in-flight summary changed persisted history")
	}
	spec.Create = false
	resumed := start(t, spec)
	call(t, resumed, "get_messages", nil)
	if f.count() != 3 || len(sessionEntries(t, spec, "compaction")) != 0 {
		t.Fatal("summary automatically replayed or fabricated on reopen")
	}
	prompt(t, resumed, "explicit input after crashed summary")
	if f.count() != 4 {
		t.Fatal("unexpected replay after next explicit input")
	}
	t.Log("SIGKILL during native summary leaves command unresolved/unknown; original history intact; reopen does not re-run summary; next explicit prompt succeeds")
}
