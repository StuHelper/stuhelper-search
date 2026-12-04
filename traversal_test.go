package search

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

type generatedCandidates struct {
	Repository
}

func (generatedCandidates) Candidates(_ context.Context, f Filter) ([]Candidate, error) {
	const all = 10001
	after, _ := strconv.Atoi(f.After)
	var out []Candidate
	for i := after + 1; i <= min(after+f.Limit, all); i++ {
		id := strconv.Itoa(i)
		out = append(out, Candidate{Document: Document{
			Target: Target{Source: "catalog", Kind: "course", ID: id}, SchoolID: "school",
			Title: "Course", Visible: true, Revision: 1, At: time.Unix(1760000000, 0).UTC(),
		}, After: id})
	}
	return out, nil
}

type visibleCandidates struct {
	Sources
}

func (visibleCandidates) Current(ctx context.Context, _ string, target Target) (Document, bool, error) {
	i, _ := strconv.Atoi(target.ID)
	items, err := (generatedCandidates{}).Candidates(ctx, Filter{After: strconv.Itoa(i - 1), Limit: 1})
	return items[0].Document, err == nil, err
}

func TestSearchCursorBindsFiltersAndLimitsCumulativeTraversal(t *testing.T) {
	svc, err := New(generatedCandidates{}, visibleCandidates{}, Config{
		QueryTimeout: time.Second, HeatWindow: 24 * time.Hour, MinimumHeatSamples: 1, HeatWeights: [4]float64{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	p := SearchParams{Kind: "course", SchoolID: "school", Limit: 99}
	page, err := svc.SearchWithParams(ctx, "reader", p)
	if err != nil || len(page.Items) != 99 || page.NextCursor == "" {
		t.Fatalf("first page length %d, err %v", len(page.Items), err)
	}
	wrong := p
	wrong.Cursor = page.NextCursor
	wrong.Query = "unrelated filter"
	if _, err := svc.SearchWithParams(ctx, "reader", wrong); !errors.Is(err, ErrInput) {
		t.Errorf("cursor from another query = %v", err)
	}

	seen := len(page.Items)
	p.Limit = 100
	for i := 0; i < 102 && page.NextCursor != ""; i++ {
		p.Cursor = page.NextCursor
		page, err = svc.SearchWithParams(ctx, "reader", p)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(page.Items)
	}
	if seen != 10000 || page.NextCursor != "" {
		t.Fatalf("examined %d candidates, more pages = %v", seen, page.NextCursor != "")
	}
}
