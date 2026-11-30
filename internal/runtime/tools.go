package runtime

import (
	"context"
	"encoding/json"
)

const MaxToolCalls = 16
const MaxToolResultBytes = 16 * 1024

type ToolCall struct {
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
type ToolResult struct {
	Output   json.RawMessage `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
	Replayed bool            `json:"replayed,omitempty"`
}
type ToolHandler func(context.Context, ToolCall) ToolResult
