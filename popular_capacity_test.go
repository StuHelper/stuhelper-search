package search_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	s "github.com/StuHelper/stuhelper-search"
)

func TestPopularExhaustedRankingUsesNoSnapshot(t *testing.T) {
	svc, _, f, db := setup(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		add(t, svc, f, doc("catalog", "course", id))
		addActivity(t, svc, f, activity("catalog", "course", id, "2026-11-09", map[string]int64{"views": 1}))
	}
	page, err := svc.Popular(ctx, "u", "course", "", 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor != "" {
		t.Errorf("the complete ranking has no continuation: %+v, %v", page, err)
	}
	var snapshots int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM search.rankings`).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Errorf("terminal first page allocated %d snapshots, error %v", snapshots, err)
	}
}

func TestPopularConcurrentFirstPagesReuseSnapshotWithBoundCursors(t *testing.T) {
	_, repo, f, db := setup(t)
	ctx := context.Background()
	clock := now
	svc, err := s.New(repo, f, s.Config{QueryTimeout: 5 * time.Second, HeatWindow: 7 * 24 * time.Hour, HeatWeights: [4]float64{1, 1, 1, 1}, MinimumHeatSamples: 1, Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		add(t, svc, f, doc("catalog", "course", id))
		addActivity(t, svc, f, activity("catalog", "course", id, "2026-11-09", map[string]int64{"views": 1}))
	}
	var wg sync.WaitGroup
	var cursors [8]string
	for i := range cursors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			page, err := svc.Popular(ctx, fmt.Sprintf("u%d", i), "course", "", 1)
			if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
				t.Errorf("first page %d: %+v, %v", i, page, err)
				return
			}
			cursors[i] = page.NextCursor
		}()
	}
	wg.Wait()
	var snapshots int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM search.rankings`).Scan(&snapshots); err != nil || snapshots != 1 {
		t.Errorf("equivalent concurrent requests allocated %d snapshots, error %v", snapshots, err)
	}
	if _, err := svc.Popular(ctx, "u1", "course", cursors[0], 1); !errors.Is(err, s.ErrInput) {
		t.Errorf("another requester could use the cursor: %v", err)
	}
	f.denied["u0/b"] = true
	last, err := svc.Popular(ctx, "u0", "course", cursors[0], 1)
	if err != nil || len(last.Items) != 1 || last.Items[0].Target.ID != "c" || last.NextCursor != "" {
		t.Fatalf("continuation should recheck revoked access and stop at the end: %+v, %v", last, err)
	}
	clock = clock.Add(24 * time.Hour)
	refreshed, err := svc.Popular(ctx, "u0", "course", "", 1)
	if err != nil || refreshed.NextCursor == "" {
		t.Fatalf("refreshed ranking should have a continuation: %+v, %v", refreshed, err)
	}
	if _, err := svc.Popular(ctx, "u0", "course", cursors[0], 1); !errors.Is(err, s.ErrSnapshotExpired) {
		t.Errorf("refreshing an expired ranking revived its old cursor: %v", err)
	}
}

func TestPopularNewRankingAtCapacityReturnsFirstPageAndKeepsExistingCursor(t *testing.T) {
	svc, _, f, db := setup(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		add(t, svc, f, doc("catalog", "course", id))
		addActivity(t, svc, f, activity("catalog", "course", id, "2026-11-09", map[string]int64{"views": 1}))
	}
	first, err := svc.Popular(ctx, "first", "course", "", 1)
	if err != nil || len(first.Items) != 1 || first.Items[0].Target.ID != "a" || first.NextCursor == "" {
		t.Fatalf("first page: %+v, %v", first, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO search.rankings(slot,token,targets,expires_at)
SELECT slot,md5(slot::text),'[]'::jsonb,$1 FROM generate_series(2,1024) AS slot`, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	whenFull, err := svc.Popular(ctx, "other", "course", "", 1)
	if err != nil || len(whenFull.Items) != 1 || whenFull.Items[0].Target.ID != "a" || whenFull.NextCursor == "" {
		t.Errorf("the existing ranking is available at capacity: %+v, %v", whenFull, err)
	}
	changed := activity("catalog", "course", "b", "2026-11-09", map[string]int64{"views": 2})
	changed.Revision++
	addActivity(t, svc, f, changed)
	whenFull, err = svc.Popular(ctx, "other", "course", "", 1)
	if err != nil || len(whenFull.Items) != 1 || whenFull.Items[0].Target.ID != "b" || whenFull.NextCursor != "" {
		t.Errorf("new ranking at capacity should yield a first page without a cursor: %+v, %v", whenFull, err)
	}
	last, err := svc.Popular(ctx, "first", "course", first.NextCursor, 1)
	if err != nil || len(last.Items) != 1 || last.Items[0].Target.ID != "b" || last.NextCursor != "" {
		t.Errorf("original cursor should still continue the original order: %+v, %v", last, err)
	}
}
