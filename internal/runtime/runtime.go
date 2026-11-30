package runtime

import (
	"context"
	"strings"
	"time"
)

type Message struct {
	Role     string `json:"role"`
	Content  string `json:"content"`
	SourceID string `json:"source_id"`
}
type Context struct {
	System   string    `json:"system"`
	Messages []Message `json:"messages"`
}
type Request struct {
	Tools              []string    `json:"tools,omitempty"`
	HandleTool         ToolHandler `json:"-"`
	RunID              string      `json:"run_id"`
	SessionID          string      `json:"session_id"`
	Runtime            string      `json:"-"`
	ModelID            string      `json:"-"`
	LastCommittedRunID string      `json:"last_committed_run_id"`
	ContextHash        string      `json:"context_hash"`
	Context            Context     `json:"context"`
}
type Runtime interface {
	Run(context.Context, Request, func(string) error) (Result, error)
}

// Mock is deterministic, has no external side effects and never claims real-model usage.
type Mock struct{ ChunkDelay time.Duration }

func (m Mock) Run(ctx context.Context, request Request, emit func(string) error) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	last := request.Context.Messages[len(request.Context.Messages)-1]
	text := []rune("Mock reply: " + last.Content)
	var result strings.Builder
	for start := 0; start < len(text); start += 32 {
		if m.ChunkDelay > 0 {
			timer := time.NewTimer(m.ChunkDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return Result{}, ctx.Err()
			case <-timer.C:
			}
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		chunk := string(text[start:min(start+32, len(text))])
		if err := emit(chunk); err != nil {
			return Result{}, err
		}
		result.WriteString(chunk)
	}
	return Result{Text: result.String(), Usage: Usage{Source: "mock"}}, nil
}
