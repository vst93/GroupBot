-- Skills were only whatever the Profile's own Pi configuration discovered, so
-- an Agent could not be given a curated skill set from GroupBot. Each entry is
-- an absolute path passed to Pi as --skill.
ALTER TABLE native_profiles ADD COLUMN skills_dirs TEXT NOT NULL DEFAULT '[]';
