package api

// Display names and descriptions are defaults for any consumer that is not the
// web client. The client maps the stable ids to its own dictionary, because it
// knows the locale; sending localised copy from here is what put Chinese into an
// English UI.
type agentToolView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Available   bool   `json:"available"`
	Reason      string `json:"reason,omitempty"`
	ModelSource string `json:"model_source,omitempty"`
}

func (a *API) agentTools() []agentToolView {
	items := []agentToolView{{
		ID: "mock", Name: "Local test tool", Description: "Used to verify the UI and flow without calling a model.", Available: true,
	}}
	piTool := agentToolView{
		ID: "pi-native", Name: "Native Pi tool carrier", Description: "The Pi CLI on the service host manages the model, session and tool configuration.", Available: a.options.NativeDevelopment && a.service.NativeChatEnabled(), ModelSource: "Pi Profile",
	}
	if !a.options.NativeDevelopment {
		piTool.Reason = "native_development_workspace_required"
	} else if !a.service.NativeChatEnabled() {
		piTool.Reason = a.service.NativeChatUnavailableReason()
	}
	items = append(items, piTool)
	return items
}
