package contextengine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"groupbot/internal/storage"
)

func TestBudgetRetainsRequiredContextAndMostRecentHistory(t *testing.T) {
	input := storage.Input{Agent: storage.Agent{Name: "Researcher", Instructions: "Never expose private information."}, Current: storage.Message{ID: "current", Role: "user", Content: "现在回答这个问题"}, HistoryCount: 3, History: []storage.Message{{ID: "new", Role: "assistant", Content: "Recent evidence"}, {ID: "huge", Role: "user", Content: strings.Repeat("旧历史", 1000)}, {ID: "old", Role: "assistant", Content: "Old evidence"}}}
	result, err := Assemble(input, 500)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(result.Context)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bytes != len(body) || result.Bytes > 500 {
		t.Fatalf("budget mismatch: %d/%d", result.Bytes, len(body))
	}
	if len(result.Context.Messages) != 2 || result.Context.Messages[0].SourceID != "new" || result.Context.Messages[1].SourceID != "current" || result.Omitted != 2 {
		t.Fatalf("unexpected selection: %+v", result)
	}
	if !strings.Contains(result.Context.System, "Never expose") {
		t.Fatal("required instructions dropped")
	}
	input.Agent.Instructions = strings.Repeat("required", 100)
	if _, err := Assemble(input, 500); !errors.Is(err, ErrBudget) {
		t.Fatalf("required context silently truncated: %v", err)
	}
}
