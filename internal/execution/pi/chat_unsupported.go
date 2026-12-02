//go:build !linux && !darwin && !windows

package pi

import "context"

// Hosts without a supported process supervisor cannot launch a native child.
func (ChatPort) Run(context.Context, ChatSpec, string, func(ChatEvent) error) ChatResult {
	return ChatResult{Code: "native_platform_unsupported", Stopped: true}
}
