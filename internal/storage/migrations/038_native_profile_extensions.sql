-- A Profile may either load its own Pi extensions/packages/MCP servers or run
-- with only the GroupBot extension. macOS manual chat forbids child processes,
-- so a Profile that loads a spawning extension fails before RPC startup.
-- Existing Profiles default to the single-process mode that the supervisor
-- actually supports; loading them is an explicit, per-Profile opt-in.
ALTER TABLE native_profiles ADD COLUMN inherit_extensions INTEGER NOT NULL DEFAULT 0 CHECK(inherit_extensions IN (0,1));
