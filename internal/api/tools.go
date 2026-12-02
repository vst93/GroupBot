package api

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
		ID: "mock", Name: "本地测试工具", Description: "用于界面和流程验证，不调用模型。", Available: true,
	}}
	piTool := agentToolView{
		ID: "pi-native", Name: "Pi 原生工具载体", Description: "由服务主机上的 Pi CLI 管理模型、Session 和工具配置。", Available: a.options.NativeDevelopment && a.service.NativeChatEnabled(), ModelSource: "Pi Profile",
	}
	if !a.options.NativeDevelopment {
		piTool.Reason = "需要使用新的原生开发工作区"
	} else if !a.service.NativeChatEnabled() {
		piTool.Reason = a.service.NativeChatUnavailableReason()
	}
	items = append(items, piTool)
	return items
}
