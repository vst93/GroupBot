package runtime

import "context"

// Legacy worker. Windows native execution needs separate process supervision.
type Codex struct{ BinaryPath, DataDir string }

func (*Codex) Run(_ context.Context, _ Request, model Model, _ func(string) error) (Result, error) {
	return Result{Usage: Usage{Source: "unknown", Provider: model.Provider, Model: model.Model}}, &Failure{Code: "runtime_unavailable"}
}
