package storage

import (
	"context"
	"testing"

	"groupbot/internal/runtime"
)

func resultWithUsage(input, output int64, cost float64) runtime.Result {
	return runtime.Result{Text: "done", Usage: runtime.Usage{Source: "fixture", InputTokens: &input, OutputTokens: &output, CostUSD: &cost}}
}

func resultWithUsageUnknown() runtime.Result {
	return runtime.Result{Text: "done", Usage: runtime.Usage{Source: "unknown"}}
}

// Unknown native usage must never be reported as zero cost: Goal budgets and
// the Owner's spend view both depend on this distinction.
func TestUsageReportSeparatesUnknownFromZero(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	// Finish and RecordUsage both require the claimed running Run.
	send(t, s, c, "usage-known", "known usage")
	known := claimed(t, s)
	if err := s.Finish(ctx, known, resultWithUsage(100, 20, 0.5), 10); err != nil {
		t.Fatal(err)
	}
	send(t, s, c, "usage-unknown", "unknown usage")
	unknown := claimed(t, s)
	if err := s.RecordUsage(ctx, unknown, resultWithUsageUnknown(), 10); err != nil {
		t.Fatal(err)
	}
	report, err := s.UsageReport(ctx, "owner", 30)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total.Runs != 2 || report.UnknownRuns != 1 {
		t.Fatalf("total: %+v", report.Total)
	}
	if report.Total.CostUSD == nil || *report.Total.CostUSD != 0.5 {
		t.Fatalf("cost should sum only known values: %+v", report.Total.CostUSD)
	}
	if len(report.ByDay) == 0 || len(report.ByAgent) != 1 || len(report.ByModel) == 0 {
		t.Fatalf("grouping: %+v", report)
	}
	// A report scoped to another owner sees nothing.
	other, err := s.UsageReport(ctx, "someone-else", 30)
	if err != nil {
		t.Fatal(err)
	}
	if other.Total.Runs != 0 || other.Total.CostUSD != nil {
		t.Fatalf("cross-owner usage leak: %+v", other.Total)
	}
	if _, err = s.UsageReport(ctx, "owner", 0); err == nil {
		t.Fatal("invalid range accepted")
	}
}

func TestRetryRunRefusesUnknownSideEffects(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	send(t, s, c, "retry-one", "retry me")
	run := claimed(t, s)
	if _, err := s.Cancel(ctx, "owner", run.ID); err != nil {
		t.Fatal(err)
	}
	// A cancelled Run with a known outcome may be re-queued.
	retried, err := s.RetryRun(ctx, "owner", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Status != "queued" || retried.ErrorCode != nil {
		t.Fatalf("retry state: %+v", retried)
	}
	// A second retry while already queued is refused rather than duplicated.
	if _, err = s.RetryRun(ctx, "owner", run.ID); err == nil {
		t.Fatal("queued Run retried twice")
	}
	// Unknown side effects must not be replayed.
	send(t, s, c, "retry-two", "unknown side effects")
	unknown := claimed(t, s)
	code := "native_resource_unknown"
	if _, err = s.db.Exec("UPDATE runs SET status='failed',error_code=? WHERE id=?", code, unknown.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RetryRun(ctx, "owner", unknown.ID); err == nil {
		t.Fatal("retry accepted unknown side effects")
	}
	// Another Owner cannot retry this Run.
	if _, err = s.RetryRun(ctx, "someone-else", run.ID); err == nil {
		t.Fatal("cross-owner retry accepted")
	}
}
