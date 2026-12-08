package storage

import (
	"context"
	"time"
)

// UsageBucket is one row of the Owner's usage report. Unknown values stay nil
// so "we do not know" is never rendered as zero cost or zero tokens.
type UsageBucket struct {
	Key               string   `json:"key"`
	Label             string   `json:"label"`
	Runs              int64    `json:"runs"`
	InputTokens       *int64   `json:"input_tokens"`
	OutputTokens      *int64   `json:"output_tokens"`
	CachedInputTokens *int64   `json:"cached_input_tokens"`
	CostUSD           *float64 `json:"cost_usd"`
	UnknownRuns       int64    `json:"unknown_runs"`
}

type UsageReport struct {
	Days        int           `json:"days"`
	Since       string        `json:"since"`
	Total       UsageBucket   `json:"total"`
	ByDay       []UsageBucket `json:"by_day"`
	ByAgent     []UsageBucket `json:"by_agent"`
	ByModel     []UsageBucket `json:"by_model"`
	NativeRuns  int64         `json:"native_runs"`
	UnknownRuns int64         `json:"unknown_runs"`
}

// UsageReport aggregates recorded usage for the Owner's own Runs. Native Runs
// often have no provider-reported usage; those are counted as unknown instead
// of contributing a fabricated zero, because Goal budgets depend on this.
func (s *Store) UsageReport(ctx context.Context, owner string, days int) (UsageReport, error) {
	if days < 1 || days > 365 {
		return UsageReport{}, ErrConflict
	}
	since := time.Now().UTC().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	report := UsageReport{Days: days, Since: since.Format(time.RFC3339)}
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(r.agent_id,''),COALESCE(a.name,''),COALESCE(u.model,''),COALESCE(u.provider,''),
		       count(*),sum(u.input_tokens),sum(u.output_tokens),sum(u.cached_input_tokens),sum(u.cost_usd),
		       sum(CASE WHEN u.run_id IS NULL OR u.cost_usd IS NULL THEN 1 ELSE 0 END),
		       sum(CASE WHEN r.runtime='pi-native' THEN 1 ELSE 0 END),
		       substr(r.created_at,1,10)
		FROM runs r
		JOIN conversations c ON c.id=r.conversation_id
		LEFT JOIN agents a ON a.id=r.agent_id
		LEFT JOIN usage_records u ON u.run_id=r.id
		WHERE c.owner_id=? AND r.created_at>=?
		GROUP BY r.agent_id,r.created_at`, owner, report.Since)
	if err != nil {
		return UsageReport{}, err
	}
	defer rows.Close()
	byDay := map[string]*UsageBucket{}
	byAgent := map[string]*UsageBucket{}
	byModel := map[string]*UsageBucket{}
	// Synthetic labels are the client's job: it knows the locale. Sending a
	// localised label from here is what put Chinese into the English usage page.
	total := UsageBucket{Key: "total"}
	for rows.Next() {
		var agentID, agentName, model, provider, day string
		var runs, nativeRuns, unknown int64
		var input, output, cached *int64
		var cost *float64
		if err = rows.Scan(&agentID, &agentName, &model, &provider, &runs, &input, &output, &cached, &cost, &unknown, &nativeRuns, &day); err != nil {
			return UsageReport{}, err
		}
		modelKey := model
		if modelKey == "" {
			modelKey = "unknown"
		}
		modelLabel := model
		if provider != "" && model != "" {
			modelLabel = provider + "/" + model
		}
		agentKey := agentID
		if agentKey == "" {
			agentKey = "unknown"
		}
		agentLabel := agentName
		addBucket(&total, runs, input, output, cached, cost, unknown)
		addBucket(bucketFor(byDay, day, day), runs, input, output, cached, cost, unknown)
		addBucket(bucketFor(byAgent, agentKey, agentLabel), runs, input, output, cached, cost, unknown)
		addBucket(bucketFor(byModel, modelKey, modelLabel), runs, input, output, cached, cost, unknown)
		report.NativeRuns += nativeRuns
	}
	if err = rows.Err(); err != nil {
		return UsageReport{}, err
	}
	report.Total = total
	report.UnknownRuns = total.UnknownRuns
	report.ByDay = sortedBuckets(byDay, true)
	report.ByAgent = sortedBuckets(byAgent, false)
	report.ByModel = sortedBuckets(byModel, false)
	return report, nil
}

func bucketFor(set map[string]*UsageBucket, key, label string) *UsageBucket {
	if bucket, ok := set[key]; ok {
		return bucket
	}
	bucket := &UsageBucket{Key: key, Label: label}
	set[key] = bucket
	return bucket
}

// addBucket accumulates without inventing values: nil stays nil unless a real
// number arrives, and the unknown counter records the gap separately.
func addBucket(bucket *UsageBucket, runs int64, input, output, cached *int64, cost *float64, unknown int64) {
	bucket.Runs += runs
	bucket.UnknownRuns += unknown
	bucket.InputTokens = addInt(bucket.InputTokens, input)
	bucket.OutputTokens = addInt(bucket.OutputTokens, output)
	bucket.CachedInputTokens = addInt(bucket.CachedInputTokens, cached)
	bucket.CostUSD = addFloat(bucket.CostUSD, cost)
}

func addInt(sum *int64, value *int64) *int64 {
	if value == nil {
		return sum
	}
	if sum == nil {
		next := *value
		return &next
	}
	next := *sum + *value
	return &next
}

func addFloat(sum *float64, value *float64) *float64 {
	if value == nil {
		return sum
	}
	if sum == nil {
		next := *value
		return &next
	}
	next := *sum + *value
	return &next
}

func sortedBuckets(set map[string]*UsageBucket, ascending bool) []UsageBucket {
	out := make([]UsageBucket, 0, len(set))
	for _, bucket := range set {
		out = append(out, *bucket)
	}
	sortSlice(out, func(a, b UsageBucket) bool {
		if ascending {
			return a.Key < b.Key
		}
		return a.Runs > b.Runs
	})
	return out
}

// sortSlice keeps the comparator local so callers cannot rely on a package-wide
// ordering that would silently change the report.
func sortSlice[T any](items []T, less func(a, b T) bool) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && less(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
