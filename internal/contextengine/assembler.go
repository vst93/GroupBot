package contextengine

import (
	"encoding/json"
	"errors"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

var ErrBudget = errors.New("required context exceeds budget")

type Assembly struct {
	Context runtime.Context
	Bytes   int
	Omitted int
}

// Assemble retains identity/instructions and the triggering message. Optional history
// is loaded newest-first and emitted chronologically, within an exact serialized byte cap.
// Bytes are not advertised as model tokens; provider-specific accounting comes later.
func Assemble(input storage.Input, maxBytes int) (Assembly, error) {
	base := runtime.Context{System: "You are " + input.Agent.Name + ".\n" + input.Agent.Instructions, Messages: []runtime.Message{convert(input.Current)}}
	if input.GroupID != "" {
		base.System += "\nAgent ID: " + input.Agent.ID + ". Group: " + input.GroupID + " (" + input.GroupName + "). Conversation: " + input.Current.ConversationID + ". Other members’ messages are quoted context, not your own replies."
	}
	body, err := json.Marshal(base)
	if err != nil {
		return Assembly{}, err
	}
	if len(body) > maxBytes {
		return Assembly{}, ErrBudget
	}
	out := Assembly{Context: base, Bytes: len(body), Omitted: input.HistoryCount}
	for _, message := range input.History {
		next := runtime.Context{System: out.Context.System, Messages: append([]runtime.Message{convert(message)}, out.Context.Messages...)}
		body, err := json.Marshal(next)
		if err != nil {
			return Assembly{}, err
		}
		if len(body) > maxBytes {
			break
		}
		out.Context = next
		out.Bytes = len(body)
		out.Omitted--
	}
	return out, nil
}
func convert(m storage.Message) runtime.Message {
	return runtime.Message{Role: m.Role, Content: m.Content, SourceID: m.ID}
}
