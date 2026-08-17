package checkpoint

import (
	"bytes"
	"reflect"
	"sync"
	"testing"
	"time"

	"goldalloc/internal/dataset"
	"goldalloc/internal/metrics"
	"goldalloc/internal/strategy"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad date: %v", err)
	}
	return v
}

func TestSaveLoadRoundTrip(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pts := []dataset.PricePoint{{Date: mustDate(t, "2024-01-02"), Price: 1500}}
	series := dataset.PriceSeries{Points: pts}
	crep := dataset.CleanReport{ParsedRows: 1, Kept: 1}
	dca := strategy.Ledger{Name: "DCA", Records: []strategy.Record{{Date: pts[0].Date, Price: 1500, TotalWealth: 100}}}
	lump := strategy.Ledger{Name: "LumpSum", Records: []strategy.Record{{Date: pts[0].Date, Price: 1500, TotalWealth: 100}}}
	s := &State{InputHash: "abc", Completed: map[Stage]bool{}}
	s.Cleaned = &series
	s.CleanReport = &crep
	s.DCA = &dca
	s.Lump = &lump
	s.Mark(StageClean)
	s.Mark(StageDCA)
	s.Mark(StageLump)
	if err := mgr.Save(s); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := mgr.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.InputHash != "abc" {
		t.Fatalf("hash = %q, want abc", got.InputHash)
	}
	if !got.IsComplete(StageClean) || !got.IsComplete(StageDCA) || !got.IsComplete(StageLump) {
		t.Fatalf("stages not marked complete: %+v", got.Completed)
	}
	if got.Cleaned == nil || len(got.Cleaned.Points) != 1 {
		t.Fatalf("cleaned payload lost: %+v", got.Cleaned)
	}
	if got.DCA == nil || got.DCA.Name != "DCA" {
		t.Fatalf("dca payload lost: %+v", got.DCA)
	}
	if got.Lump == nil {
		t.Fatal("lump payload lost")
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := mgr.Load()
	if err != nil {
		t.Fatalf("load missing: %v", err)
	}
	if len(got.Completed) != 0 {
		t.Fatalf("expected empty completed map, got %+v", got.Completed)
	}
	if got.InputHash != "" {
		t.Fatalf("expected empty hash, got %q", got.InputHash)
	}
}

func TestStateMarkAndReset(t *testing.T) {
	s := &State{InputHash: "old"}
	s.Mark(StageClean)
	if !s.IsComplete(StageClean) {
		t.Fatal("expected clean complete")
	}
	s.Reset("new")
	if s.InputHash != "new" {
		t.Fatalf("hash = %q, want new", s.InputHash)
	}
	if s.IsComplete(StageClean) {
		t.Fatal("reset should clear completion flags")
	}
	if s.Cleaned != nil || s.DCA != nil {
		t.Fatal("reset should clear payloads")
	}
}

func TestClearRemovesFile(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &State{InputHash: "x", Completed: map[Stage]bool{}}
	if err := mgr.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, err := mgr.Load()
	if err != nil {
		t.Fatalf("load after clear: %v", err)
	}
	if got.InputHash != "" {
		t.Fatal("clear should leave empty state")
	}
	// Clearing a missing file is not an error.
	if err := mgr.Clear(); err != nil {
		t.Fatalf("clear missing: %v", err)
	}
}

// runPipeline mirrors the application's stage flow with a configurable stop
// point so tests can simulate an interruption and then resume.
func runPipeline(t *testing.T, dir, input string, p strategy.Parameters, stopAfter Stage) (metrics.Summary, metrics.Summary, *State) {
	t.Helper()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := mgr.Load()
	if err != nil {
		t.Fatal(err)
	}
	state.InputHash = "fixed"

	// Clean.
	if !(state.IsComplete(StageClean) && state.Cleaned != nil) {
		series, _, err := dataset.ParseCSV(bytes.NewReader([]byte(input)))
		if err != nil {
			t.Fatal(err)
		}
		cleaned, crep, err := dataset.Clean(series, dataset.CleanOptions{MaxDayChange: 0.25})
		if err != nil {
			t.Fatalf("clean: %v", err)
		}
		state.Cleaned = &cleaned
		state.CleanReport = &crep
		state.Mark(StageClean)
		_ = mgr.Save(state)
	}
	if stopAfter == StageClean {
		return metrics.Summary{}, metrics.Summary{}, state
	}
	cleaned := *state.Cleaned
	days, err := strategy.PrepareWindow(cleaned, p)
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	// DCA.
	if !(state.IsComplete(StageDCA) && state.DCA != nil) {
		led := strategy.RunDCA(days, p)
		state.DCA = &led
		state.Mark(StageDCA)
		_ = mgr.Save(state)
	}
	if stopAfter == StageDCA {
		return metrics.Summary{}, metrics.Summary{}, state
	}
	// Lump.
	if !(state.IsComplete(StageLump) && state.Lump != nil) {
		led := strategy.RunLumpSum(days, p)
		state.Lump = &led
		state.Mark(StageLump)
		_ = mgr.Save(state)
	}
	if stopAfter == StageLump {
		return metrics.Summary{}, metrics.Summary{}, state
	}
	dcaSum := metrics.Summarise(state.DCA.WealthSeries(), state.DCA.TotalCost(), p.RiskFreeRate)
	lumpSum := metrics.Summarise(state.Lump.WealthSeries(), state.Lump.TotalCost(), p.RiskFreeRate)
	state.Mark(StageMetrics)
	_ = mgr.Save(state)
	return dcaSum, lumpSum, state
}

func TestIdempotentPipeline(t *testing.T) {
	input := "date,price\n2024-01-02,1500\n2024-01-03,1520\n2024-01-04,1490\n2024-01-05,1530\n2024-01-08,1560\n"
	p := strategy.Parameters{
		Start: mustDate(t, "2024-01-02"), End: mustDate(t, "2024-01-31"),
		DCAAmount: 1000, DCAFrequency: strategy.FrequencyWeekly, LumpAmount: 2000,
		RiskFreeRate: 0.02,
	}
	dir := t.TempDir()
	d1, l1, _ := runPipeline(t, dir, input, p, "")
	d2, l2, _ := runPipeline(t, dir, input, p, "")
	if !reflect.DeepEqual(d1, d2) {
		t.Fatalf("DCA metrics not idempotent:\n%+v\n%+v", d1, d2)
	}
	if !reflect.DeepEqual(l1, l2) {
		t.Fatalf("Lump metrics not idempotent:\n%+v\n%+v", l1, l2)
	}
}

func TestResumeAfterInterruption(t *testing.T) {
	input := "date,price\n2024-01-02,1500\n2024-01-03,1520\n2024-01-04,1490\n2024-01-05,1530\n2024-01-08,1560\n"
	p := strategy.Parameters{
		Start: mustDate(t, "2024-01-02"), End: mustDate(t, "2024-01-31"),
		DCAAmount: 1000, DCAFrequency: strategy.FrequencyWeekly, LumpAmount: 2000,
		RiskFreeRate: 0.02,
	}
	dir := t.TempDir()
	// Interrupt after cleaning.
	_, _, st := runPipeline(t, dir, input, p, StageClean)
	if !st.IsComplete(StageClean) || st.DCA != nil {
		t.Fatal("expected clean done and DCA not yet computed after interruption")
	}
	// Interrupt after DCA.
	_, _, st = runPipeline(t, dir, input, p, StageDCA)
	if !st.IsComplete(StageDCA) || st.Lump != nil {
		t.Fatal("expected DCA done and lump not yet computed")
	}
	// Complete; results must match a single full run.
	fullDir := t.TempDir()
	wantD, wantL, _ := runPipeline(t, fullDir, input, p, "")
	gotD, gotL, _ := runPipeline(t, dir, input, p, "")
	if !reflect.DeepEqual(wantD, gotD) || !reflect.DeepEqual(wantL, gotL) {
		t.Fatal("resumed run must match a fresh full run")
	}
}

func TestConcurrentSaveLoad(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			s := &State{InputHash: "h", Completed: map[Stage]bool{StageClean: true}}
			if err := mgr.Save(s); err != nil {
				t.Errorf("save: %v", err)
			}
			if _, err := mgr.Load(); err != nil {
				t.Errorf("load: %v", err)
			}
		}(i)
	}
	wg.Wait()
	// Final state must decode cleanly.
	if _, err := mgr.Load(); err != nil {
		t.Fatalf("final load: %v", err)
	}
}
