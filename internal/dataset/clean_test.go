package dataset

import (
	"strings"
	"testing"
	"time"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad date %s: %v", s, err)
	}
	return d
}

func TestParseCSVValid(t *testing.T) {
	in := "date,price\n2024-01-02,1500.00\n2024-01-03,1510.50\n"
	s, errs, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("expected no parse errors, got %d", len(errs))
	}
	if len(s.Points) != 2 {
		t.Fatalf("expected 2 points, got %d", len(s.Points))
	}
	if s.Points[0].Price != 1500.00 {
		t.Fatalf("expected first price 1500, got %v", s.Points[0].Price)
	}
}

func TestParseCSVSkipsHeaderOnlyWhenFirst(t *testing.T) {
	// A header that appears mid-file must not be skipped.
	in := "2024-01-02,1500\ndate,price\n2024-01-03,1510\n"
	s, errs, err := ParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(s.Points) != 2 {
		t.Fatalf("expected 2 points (header mid-file parsed as bad row error), got %d", len(s.Points))
	}
	if len(errs) != 1 {
		t.Fatalf("expected 1 parse error for the mid-file header row, got %d", len(errs))
	}
}

func TestCleanRemovesWeekendsAndNonPositive(t *testing.T) {
	// 2024-01-06 is Saturday, 2024-01-07 is Sunday; price 0 is invalid.
	in := PriceSeries{Points: []PricePoint{
		{Date: mustDate(t, "2024-01-02"), Price: 1500},
		{Date: mustDate(t, "2024-01-06"), Price: 1510}, // Sat -> removed
		{Date: mustDate(t, "2024-01-07"), Price: 1520}, // Sun -> removed
		{Date: mustDate(t, "2024-01-08"), Price: 0},    // non-positive -> removed
		{Date: mustDate(t, "2024-01-09"), Price: 1530},
	}}
	out, rep, err := Clean(in, CleanOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Kept != 2 {
		t.Fatalf("expected 2 kept, got %d", rep.Kept)
	}
	if rep.RemovedNonTrading != 2 {
		t.Fatalf("expected 2 non-trading removed, got %d", rep.RemovedNonTrading)
	}
	if rep.RemovedNonPositive != 1 {
		t.Fatalf("expected 1 non-positive removed, got %d", rep.RemovedNonPositive)
	}
	if out.Points[1].Price != 1530 {
		t.Fatalf("expected last kept price 1530, got %v", out.Points[1].Price)
	}
}

func TestCleanAnomaly(t *testing.T) {
	in := PriceSeries{Points: []PricePoint{
		{Date: mustDate(t, "2024-01-02"), Price: 1500},
		{Date: mustDate(t, "2024-01-03"), Price: 2400}, // +60% -> anomaly with threshold 0.25
		{Date: mustDate(t, "2024-01-04"), Price: 1510},
	}}
	out, rep, err := Clean(in, CleanOptions{MaxDayChange: 0.25})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.RemovedAnomaly != 1 {
		t.Fatalf("expected 1 anomaly removed, got %d", rep.RemovedAnomaly)
	}
	if len(out.Points) != 2 {
		t.Fatalf("expected 2 kept, got %d", len(out.Points))
	}
	if out.Points[1].Price != 1510 {
		t.Fatalf("expected last kept 1510, got %v", out.Points[1].Price)
	}
}

func TestCleanDedupKeepsLast(t *testing.T) {
	in := PriceSeries{Points: []PricePoint{
		{Date: mustDate(t, "2024-01-02"), Price: 1500},
		{Date: mustDate(t, "2024-01-02"), Price: 1490}, // duplicate -> overwrite
		{Date: mustDate(t, "2024-01-03"), Price: 1510},
	}}
	out, rep, err := Clean(in, CleanOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Deduplicated != 1 {
		t.Fatalf("expected 1 dedup, got %d", rep.Deduplicated)
	}
	if out.Points[0].Price != 1490 {
		t.Fatalf("expected dedup to keep last (1490), got %v", out.Points[0].Price)
	}
}

func TestCleanTooFewPointsErrors(t *testing.T) {
	in := PriceSeries{Points: []PricePoint{
		{Date: mustDate(t, "2024-01-02"), Price: 1500},
	}}
	_, _, err := Clean(in, CleanOptions{})
	if err == nil {
		t.Fatal("expected error for too few points, got nil")
	}
}

func TestWindow(t *testing.T) {
	s := PriceSeries{Points: []PricePoint{
		{Date: mustDate(t, "2024-01-02"), Price: 1500},
		{Date: mustDate(t, "2024-01-03"), Price: 1510},
		{Date: mustDate(t, "2024-01-04"), Price: 1520},
		{Date: mustDate(t, "2024-01-05"), Price: 1530},
	}}
	w := s.Window(mustDate(t, "2024-01-03"), mustDate(t, "2024-01-04"))
	if len(w.Points) != 2 {
		t.Fatalf("expected 2 points in window, got %d", len(w.Points))
	}
	if w.Points[0].Price != 1510 || w.Points[1].Price != 1520 {
		t.Fatalf("unexpected window points: %+v", w.Points)
	}
}
