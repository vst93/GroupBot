package runtime

import (
	"context"
	"errors"
	"os"

	"groupbot/internal/execution/acp"
)

// ACP is an opt-in Agent Client Protocol runtime. The ACP process owns its
// model context and session; GroupBot sends only the current user turn.
type ACP struct {
	Client *acp.Client
	CWD    string
}

func (a *ACP) Run(ctx context.Context, request Request, model Model, emit func(string) error) (Result, error) {
	if a == nil || a.Client == nil {
		return Result{}, &Failure{Code: "runtime_unavailable"}
	}
	prompt := ""
	if len(request.Context.Messages) > 0 {
		prompt = request.Context.Messages[len(request.Context.Messages)-1].Content
	}
	if prompt == "" {
		return Result{}, &Failure{Code: "input_unavailable"}
	}
	cwd := a.CWD
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return Result{}, &Failure{Code: "cwd_unavailable"}
		}
	}
	response, err := a.Client.Run(ctx, acp.Request{SessionKey: request.SessionID, CWD: cwd, Prompt: prompt}, emit)
	if err != nil {
		if errors.Is(err, acp.ErrCancelled) {
			return Result{}, &Failure{Code: "cancelled", Uncertain: true}
		}
		return Result{}, &Failure{Code: "acp_failed", Uncertain: true}
	}
	return Result{Text: response.Text, Usage: Usage{Source: "acp", Provider: model.Provider, Model: model.Model}}, nil
}
