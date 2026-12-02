-- Explicit Owner assignment enables only organization metadata operations.
-- It does not authorize workspace access, shell tools or background dispatch.
ALTER TABLE tasks ADD COLUMN native_agent_id TEXT REFERENCES agents(id);
