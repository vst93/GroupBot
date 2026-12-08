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
	// Mode selects extension inheritance and the macOS process policy.
	Mode NativeProfileMode
	// Skills are absolute skill paths handed to Pi as repeated --skill flags.
	Skills []string
	// Nil inherits the server account environment; explicit env is for tests.
	Env []string
}
type ChatEvent struct {
	Kind string
	Text string
	Name string
}
type ChatResult struct {
	NativeID, Text, Code, Diagnostic string
	// RefusedTool names the first tool the product Extension blocked during a
	// Run that still produced an answer. It is not an error: the reply stands,
	// and the refusal is surfaced as an advisory instead of a failed Run.
	RefusedTool                                      string
	Submitted, Accepted, Settled, Stopped, Persisted bool
}
