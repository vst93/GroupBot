//go:build !linux && !darwin && !windows

package pi

import "context"

func (ChatPort) CheckCLI(context.Context, ChatSpec) string {
	return "native_platform_unsupported"
}

// Hosts without a supported process supervisor cannot launch a native child.
func (ChatPort) Run(context.Context, ChatSpec, string, func(ChatEvent) error) ChatResult {
	return ChatResult{Code: "native_platform_unsupported", Stopped: true}
}
