package strategy

import (
	"math"
	"reflect"
	"testing"
	"time"

	"goldalloc/internal/dataset"
)

func d(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad date %s: %v", s, err)
	}
	return v
}

func days(t *testing.T, from string, n int) []dataset.PricePoint {
	t.Helper()
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		t.Fatalf("bad date: %v", err)
	}
	out := make([]dataset.PricePoint, 0, n)
	cur := start
	for len(out) < n {
		wd := cur.Weekday()
		if wd != time.Saturday && wd != time.Sunday {
			out = append(out, dataset.PricePoint{Date: cur, Price: 1500})
		}
		cur = cur.AddDate(0, 0, 1)
	}
	return out
}

func TestParseFrequency(t *testing.T) {
	cases := []struct {
		in   string
		want DCAFrequency
		ok   bool
	}{
		{"daily", FrequencyDaily, true},
		{"weekly", FrequencyWeekly, true},
		{"monthly", FrequencyMonthly, true},
		{"hourly", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, err := ParseFrequency(c.in)
		if c.ok && err != nil {
			t.Errorf("ParseFrequency(%q) unexpected error: %v", c.in, err)
		}
		if !c.ok && err == nil {
			t.Errorf("ParseFrequency(%q) expected error, got nil", c.in)
		}
		if c.ok && got != c.want {
			t.Errorf("ParseFrequency(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDCAScheduleMonthly(t *testing.T) {
	// January first weekday + February first weekday -> 2 investments.
	ds := days(t, "2024-01-02", 35) // ~5 weeks of trading days
	sched := dcaSchedule(ds, FrequencyMonthly)
	if len(sched) != 2 {
		t.Fatalf("expected 2 monthly investments, got %d", len(sched))
	}
	if !sched[0] {
		t.Fatal("expected first day to be an investment day")
	}
	// The second investment must fall on the first trading day of February.
	var secondIdx int
	for i := range ds {
		if sched[i] && i != 0 {
			secondIdx = i
			break
		}
	}
	if ds[secondIdx].Date.Month() != time.February {
		t.Fatalf("expected second investment in February, got %s", ds[secondIdx].Date)
	}
}

func TestRunLumpSum(t *testing.T) {
	ds := days(t, "2024-01-02", 5)
	// Override prices to a known rising path.
	ds[0].Price = 100
	for i := 1; i < len(ds); i++ {
		ds[i].Price = 100 + float64(i)*10
	}
	led := RunLumpSum(ds, Parameters{LumpAmount: 1000})
	if led.TotalCost() != 1000 {
		t.Fatalf("expected cost 1000, got %v", led.TotalCost())
	}
	// Shares = 1000/100 = 10; final price 140 -> wealth 1400.
	wantShares := 10.0
	if math.Abs(led.Records[0].SharesHeld-wantShares) > 1e-9 {
		t.Fatalf("expected shares %v, got %v", wantShares, led.Records[0].SharesHeld)
	}
	if math.Abs(led.FinalWealth()-1400) > 1e-9 {
		t.Fatalf("expected final wealth 1400, got %v", led.FinalWealth())
	}
	// Cash always zero for lump sum.
	if led.Records[2].Cash != 0 {
		t.Fatalf("expected lump cash 0, got %v", led.Records[2].Cash)
	}
}

func TestRunDCABudgetAndCashDrag(t *testing.T) {
	ds := days(t, "2024-01-02", 40)
	led := RunDCA(ds, Parameters{DCAAmount: 100, DCAFrequency: FrequencyMonthly})
	// Monthly over ~8 weeks -> 2 investments -> budget 200.
	sched := dcaSchedule(ds, FrequencyMonthly)
	budget := 100.0 * float64(len(sched))
	if budget != 200 {
		t.Fatalf("expected budget 200, got %v", budget)
	}
	// First day: after investing 100, wealth = budget (cash drag = full budget).
	if math.Abs(led.Records[0].TotalWealth-budget) > 1e-9 {
		t.Fatalf("expected first-day wealth = budget %v, got %v", budget, led.Records[0].TotalWealth)
	}
	// Total cost grows to budget by the end.
	if math.Abs(led.TotalCost()-budget) > 1e-9 {
		t.Fatalf("expected final cost = budget %v, got %v", budget, led.TotalCost())
	}
	// Final cash must be zero (all deployed).
	if led.Records[len(led.Records)-1].Cash != 0 {
		t.Fatalf("expected final cash 0, got %v", led.Records[len(led.Records)-1].Cash)
	}
}

func TestRunDCAReproducible(t *testing.T) {
	ds := days(t, "2024-01-02", 40)
	p := Parameters{DCAAmount: 100, DCAFrequency: FrequencyWeekly}
	first := RunDCA(ds, p)
	second := RunDCA(ds, p)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("DCA ledger must be identical across runs for identical input")
	}
}

func TestPrepareWindowHoldDays(t *testing.T) {
	cleaned := dataset.PriceSeries{Points: days(t, "2024-01-02", 40)}
	got, err := PrepareWindow(cleaned, Parameters{Start: d(t, "2024-01-02"), HoldDays: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Hold-days=10 from Jan 2 -> window ends Jan 12 (inclusive). Trading days only.
	for _, p := range got {
		if p.Date.Before(d(t, "2024-01-02")) || p.Date.After(d(t, "2024-01-12")) {
			t.Fatalf("point %s outside hold-days window", p.Date)
		}
	}
}

func TestPrepareWindowEmptyErrors(t *testing.T) {
	cleaned := dataset.PriceSeries{Points: days(t, "2024-01-02", 40)}
	_, err := PrepareWindow(cleaned, Parameters{Start: d(t, "2025-01-01"), End: d(t, "2025-01-10")})
	if err == nil {
		t.Fatal("expected error for empty window, got nil")
	}
}

func TestPrepareWindowEndBeforeStart(t *testing.T) {
	cleaned := dataset.PriceSeries{Points: days(t, "2024-01-02", 40)}
	_, err := PrepareWindow(cleaned, Parameters{Start: d(t, "2024-02-01"), End: d(t, "2024-01-01")})
	if err == nil {
		t.Fatal("expected error for end before start, got nil")
	}
}
