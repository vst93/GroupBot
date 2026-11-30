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
	RunID, SessionID string
	Context          Context
}
type Runtime interface {
	Run(context.Context, Request, func(string) error) (string, error)
}

// Mock is deterministic, has no external side effects and never claims real-model usage.
type Mock struct{ ChunkDelay time.Duration }

func (m Mock) Run(ctx context.Context, request Request, emit func(string) error) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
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
				return "", ctx.Err()
			case <-timer.C:
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		chunk := string(text[start:min(start+32, len(text))])
		if err := emit(chunk); err != nil {
			return "", err
		}
		result.WriteString(chunk)
	}
	return result.String(), nil
}
