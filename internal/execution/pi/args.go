package pi

// nativeArgs builds the complete Pi argument list for one native invocation.
//
// A Profile that does not inherit extensions loads only the GroupBot extension.
// That is not just a smaller surface: when the macOS process policy also denies
// child processes, any Profile extension, package install or stdio MCP server
// that spawns during load aborts Pi before it can answer the first RPC command.
// Skill discovery, model selection, login and AGENTS.md context are unaffected
// either way.
//
// A probe uses no Session: it must not create, reuse or repair a native file
// just to prove the CLI can start.
func nativeArgs(spec Spec) []string {
	args := []string{"--mode", "rpc"}
	if !spec.Mode.InheritExtensions {
		// --no-extensions also disables built-in extensions, so MCP is only kept
		// when the Profile is trusted with its own extension set.
		args = append(args, "--no-extensions", "--no-mcp")
	}
	if spec.NoSession {
		args = append(args, "--no-session")
	} else {
		args = append(args, "--session", spec.SessionFile)
	}
	args = append(args, "-e", spec.Extension)
	if spec.AgentDir != "" {
		args = append(args, "--agent-dir", spec.AgentDir)
	}
	// Explicit skill references. Pi keeps the full instructions out of context
	// until the model reads SKILL.md, so this does not inflate every turn.
	for _, skill := range spec.Skills {
		args = append(args, "--skill", skill)
	}
	return args
}
