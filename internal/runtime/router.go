package runtime

import "context"

// Router dispatches only the execution carriers that remain product-owned:
// deterministic mock and ACP. Native Pi is launched through the separate
// Pi RPC port in internal/execution/pi and never through this interface.
type Router struct {
	Models []Model
	ACP    *ACP
	Mock   Mock
}

func (r *Router) Close() error {
	if r != nil && r.ACP != nil && r.ACP.Client != nil {
		return r.ACP.Client.Close()
	}
	return nil
}

func (r *Router) Run(ctx context.Context, request Request, emit func(string) error) (Result, error) {
	if request.Runtime == "mock" {
		return r.Mock.Run(ctx, request, emit)
	}
	if request.Runtime != "acp" || r.ACP == nil {
		return Result{}, &Failure{Code: "runtime_unavailable"}
	}
	for _, model := range r.Models {
		if model.ID == request.ModelID && model.Runtime == "acp" {
			return r.ACP.Run(ctx, request, model, emit)
		}
	}
	return Result{}, &Failure{Code: "model_unavailable"}
}
