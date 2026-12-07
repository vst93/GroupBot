package pi

// NativeProfileMode selects how much of the Profile's own Pi environment and how
// strict a process policy a native run uses. Both dimensions are per-Profile so
// an operator can trade containment for compatibility without editing global
// configuration.
type NativeProfileMode struct {
	// InheritExtensions loads the Profile's own extensions, packages and MCP
	// servers instead of only the GroupBot extension.
	InheritExtensions bool
	// DenyChildProcesses applies the macOS single-process policy. It blocks the
	// Pi launcher shim itself (Volta, nvm, Homebrew, wrapper scripts) because a
	// shim resolves its own path by forking, so it is only safe with a real
	// executable entry point that never spawns.
	DenyChildProcesses bool
}
