package pi

import "runtime"

const PlatformSupported = runtime.GOOS == "linux" || runtime.GOOS == "darwin" || runtime.GOOS == "windows"
const UnsupportedPlatformMessage = "Native Pi execution requires a supported process supervisor on Linux, macOS or Windows"

// ChatPort owns no model history. Every invocation sends one new user message
// and restores the same native reference; cold processes bound idle/background
// lifetime until a supervised warm pool is qualified.
type ChatPort struct {
	Extension string
	APIURL    string
	Env       []string
}
type ChatSpec struct {
	Binary, CWD, AgentDir, SessionFile, NativeID, ModelID string
	Create                                                bool
	MaxSeconds                                            int
	// InheritExtensions loads the Profile's own extensions, packages and MCP
	// servers. The product extension alone is the default: the macOS supervisor
	// denies child processes, so a spawning extension fails before RPC start.
	InheritExtensions bool
	// Nil inherits the server account environment; explicit env is for tests.
	Env []string
}
type ChatEvent struct {
	Kind string
	Text string
	Name string
}
type ChatResult struct {
	NativeID, Text, Code, Diagnostic                 string
	Submitted, Accepted, Settled, Stopped, Persisted bool
}
