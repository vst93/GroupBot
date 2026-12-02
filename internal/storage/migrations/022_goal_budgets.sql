CREATE TABLE goal_budgets (
 goal_id TEXT PRIMARY KEY REFERENCES goals(id) ON DELETE CASCADE,
 daily_run_limit INTEGER CHECK(daily_run_limit IS NULL OR daily_run_limit BETWEEN 1 AND 10000),
 daily_cost_limit_usd REAL CHECK(daily_cost_limit_usd IS NULL OR daily_cost_limit_usd > 0),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL,
 CHECK(daily_run_limit IS NOT NULL OR daily_cost_limit_usd IS NOT NULL)
);
