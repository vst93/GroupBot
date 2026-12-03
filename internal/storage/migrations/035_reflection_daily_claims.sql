CREATE TABLE reflection_daily_claims (
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 claim_day TEXT NOT NULL,
 claims INTEGER NOT NULL CHECK(claims > 0),
 PRIMARY KEY(group_id,claim_day)
);

-- Older rows lack claim timestamps. Charge their recorded attempts to the
-- upgrade day when the row changed that day or still holds a lease.
INSERT INTO reflection_daily_claims(group_id,claim_day,claims)
SELECT group_id,date('now'),sum(attempt)
FROM reflection_requests
WHERE attempt > 0 AND (status='leased' OR substr(updated_at,1,10)>=date('now'))
GROUP BY group_id;
