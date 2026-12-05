package search_test

import (
	"context"
	"errors"
	"testing"
	"time"

	s "github.com/StuHelper/stuhelper-search"
)

func TestPublishedHeatWindowAcrossInstancesAndSnapshots(t *testing.T) {
	seed, repo, source, _ := setup(t)
	ctx := t.Context()
	add(t, seed, source, doc("catalog", "course", "older"))
	add(t, seed, source, doc("catalog", "course", "today"))
	addActivity(t, seed, source, activity("catalog", "course", "older", "2026-11-04", map[string]int64{"views": 8}))
	addActivity(t, seed, source, activity("catalog", "course", "today", "2026-11-09", map[string]int64{"views": 2}))

	policy := s.RankingPolicy{Weights: [4]float64{1}, MinimumSamples: 1}
	config := s.Config{
		QueryTimeout: time.Second, HeatWindow: 7 * 24 * time.Hour, HeatWeights: policy.Weights, MinimumHeatSamples: 1,
		Now:                  func() time.Time { return now },
		ResolveRankingPolicy: func(context.Context) (s.RankingPolicy, error) { return policy, nil },
	}
	left, err := s.New(repo, source, config)
	if err != nil {
		t.Fatal(err)
	}
	right, err := s.New(repo, source, config)
	if err != nil {
		t.Fatal(err)
	}
	first, err := left.Popular(ctx, "u", "course", "", 1)
	if err != nil || first.WindowDays != 7 || len(first.Items) != 1 || first.Items[0].Target.ID != "older" || first.NextCursor == "" {
		t.Fatalf("initial ranking: %+v, %v", first, err)
	}
	policy.WindowDays = 2
	narrow, err := right.Popular(ctx, "u", "course", "", 10)
	if err != nil || narrow.WindowDays != 2 || len(narrow.Items) != 1 || narrow.Items[0].Target.ID != "today" {
		t.Fatalf("narrow ranking: %+v, %v", narrow, err)
	}
	continued, err := right.Popular(ctx, "u", "course", first.NextCursor, 10)
	if err != nil || continued.WindowDays != 7 || len(continued.Items) != 1 || continued.Items[0].Target.ID != "today" {
		t.Fatalf("old snapshot: %+v, %v", continued, err)
	}
	if err := right.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := right.Status(ctx)
	if err != nil || state.ActivityWindowFrom != "2026-11-03" || state.ActivityWindowTo != "2026-11-10" {
		t.Fatalf("rebuild still covers seven days: %+v, %v", state, err)
	}
	policy.WindowDays = 7
	restored, err := left.Popular(ctx, "u", "course", "", 10)
	if err != nil || restored.WindowDays != 7 || len(restored.Items) != 2 || restored.Items[0].Target.ID != "older" {
		t.Fatalf("restored ranking: %+v, %v", restored, err)
	}
	policy.WindowDays = 8
	if _, err := left.Popular(ctx, "u", "course", "", 10); !errors.Is(err, s.ErrUnavailable) {
		t.Fatalf("policy above deployment window: %v", err)
	}
}

func TestHeatWindowRequiresVerifiedProjectionCoverage(t *testing.T) {
	_, repo, source, db := setup(t)
	ctx := t.Context()
	clock := now
	service, err := s.New(repo, source, s.Config{
		QueryTimeout: time.Second, HeatWindow: 7 * 24 * time.Hour, HeatWeights: [4]float64{1}, MinimumHeatSamples: 1,
		Now: func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		if got, err := service.VerifiedHeatWindowDays(ctx); err != nil || got != want {
			t.Fatalf("verified days = %d, want %d: %v", got, want, err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE search.state SET activity_from=NULL, activity_to=NULL WHERE id"); err != nil {
		t.Fatal(err)
	}
	check(0)
	if _, err := db.ExecContext(ctx, "UPDATE search.state SET ready=true, rebuilt_at='2026-11-09T12:00:00Z', activity_from='2026-11-05', activity_to='2026-11-10' WHERE id"); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := service.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	check(7)
	clock = clock.AddDate(0, 0, 1)
	check(0)
	clock = now
	if err := repo.Rebuild(ctx, func(func([]s.Document) error, func([]s.ActivitySnapshot) error) error { return nil }); err != nil {
		t.Fatal(err)
	}
	check(0)
}
