-- The macOS seatbelt single-process policy becomes a per-Profile choice.
-- It blocked the Pi launcher shim itself, not just spawning extensions: Volta,
-- nvm, Homebrew and wrapper entry points resolve their own path by forking, so
-- Pi exited before the RPC handshake. Existing Profiles keep the previous
-- strict policy until an operator relaxes it explicitly.
ALTER TABLE native_profiles ADD COLUMN deny_child_processes INTEGER NOT NULL DEFAULT 1 CHECK(deny_child_processes IN (0,1));
