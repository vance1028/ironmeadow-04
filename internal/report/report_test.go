package report

import (
	"strings"
	"testing"
	"time"

	"goldalloc/internal/dataset"
	"goldalloc/internal/metrics"
	"goldalloc/internal/strategy"
)

func mkLedger(name string, wealth []float64, cost float64) strategy.Ledger {
	recs := make([]strategy.Record, len(wealth))
	for i, w := range wealth {
		recs[i] = strategy.Record{Date: time.Date(2024, 1, 2+i, 0, 0, 0, 0, time.UTC), Price: 100, TotalWealth: w, CostBasis: cost}
	}
	return strategy.Ledger{Name: name, Records: recs}
}

func TestWriteContainsSections(t *testing.T) {
	c := Comparison{
		Start:       time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
		End:         time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		CleanReport: dataset.CleanReport{ParsedRows: 5, Kept: 5},
		DCA:         mkLedger("DCA", []float64{1000, 1100, 1200}, 1000),
		Lump:        mkLedger("LumpSum", []float64{1000, 1050, 1150}, 1000),
		DCASummary:  metrics.Summary{CumulativeReturn: 0.2, MaxDrawdown: 0.0, AnnualVolatility: 0.1, SharpeRatio: 1.0},
		LumpSummary: metrics.Summary{CumulativeReturn: 0.15, MaxDrawdown: 0.05, AnnualVolatility: 0.1, SharpeRatio: 0.8},
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatalf("write: %v", err)
	}
	out := sb.String()
	for _, want := range []string{"Gold Allocation Comparison", "Data cleaning:", "Per-period detail:", "Metrics comparison:", "Conclusion:"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing section %q", want)
		}
	}
	if !strings.Contains(out, "DCA") || !strings.Contains(out, "LumpSum") {
		t.Error("report must name both strategies")
	}
}

func TestConcludeDominance(t *testing.T) {
	// DCA higher return and smaller drawdown -> DCA dominates.
	d := metrics.Summary{CumulativeReturn: 0.2, MaxDrawdown: 0.05}
	l := metrics.Summary{CumulativeReturn: 0.1, MaxDrawdown: 0.15}
	msg := Conclude(d, l)
	if !strings.Contains(msg, "DCA dominates") {
		t.Fatalf("expected DCA dominates, got %q", msg)
	}
}

func TestConcludeLumpDominance(t *testing.T) {
	// Lump higher return and smaller drawdown -> lump dominates.
	d := metrics.Summary{CumulativeReturn: 0.1, MaxDrawdown: 0.15}
	l := metrics.Summary{CumulativeReturn: 0.2, MaxDrawdown: 0.05}
	msg := Conclude(d, l)
	if !strings.Contains(msg, "Lump-sum dominates") {
		t.Fatalf("expected Lump-sum dominates, got %q", msg)
	}
}

func TestConcludeTradeOff(t *testing.T) {
	// DCA returns more but draws down more -> trade-off.
	d := metrics.Summary{CumulativeReturn: 0.2, MaxDrawdown: 0.15}
	l := metrics.Summary{CumulativeReturn: 0.1, MaxDrawdown: 0.05}
	msg := Conclude(d, l)
	if !strings.Contains(msg, "Trade-off") {
		t.Fatalf("expected trade-off, got %q", msg)
	}
}
