package metrics

import (
	"math"
	"testing"
)

const tol = 1e-9

func approx(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func TestCumulativeReturn(t *testing.T) {
	wealth := []float64{1000, 1100, 1200}
	approx(t, "cumulative return", CumulativeReturn(wealth, 1000), 0.2)
	// Degenerate: zero cost -> 0 to avoid divide-by-zero.
	approx(t, "zero cost", CumulativeReturn(wealth, 0), 0)
	approx(t, "empty", CumulativeReturn(nil, 1000), 0)
}

func TestMaxDrawdown(t *testing.T) {
	wealth := []float64{1000, 1200, 900, 1100}
	// Peak 1200, trough 900 -> 25% drawdown.
	approx(t, "max drawdown", MaxDrawdown(wealth), 0.25)
	// Monotonically rising -> 0 drawdown.
	approx(t, "no drawdown", MaxDrawdown([]float64{100, 110, 120}), 0)
	approx(t, "empty", MaxDrawdown(nil), 0)
}

func TestDailyReturns(t *testing.T) {
	wealth := []float64{1000, 1100, 1210}
	r := DailyReturns(wealth)
	if len(r) != 2 {
		t.Fatalf("expected 2 returns, got %d", len(r))
	}
	approx(t, "r0", r[0], 0.1)
	approx(t, "r1", r[1], 0.1)
	// Too short -> nil.
	if DailyReturns([]float64{1000}) != nil {
		t.Fatal("expected nil for single-point series")
	}
}

func TestAnnualVolatility(t *testing.T) {
	// Returns 0.1 and 0.2 -> population std 0.05 -> annualised 0.05*sqrt(252).
	wealth := []float64{100, 110, 132}
	want := 0.05 * math.Sqrt(252)
	approx(t, "annual volatility", AnnualVolatility(wealth), want)
	// Constant series -> zero volatility.
	approx(t, "zero vol", AnnualVolatility([]float64{100, 100, 100}), 0)
}

func TestSharpe(t *testing.T) {
	// Returns 0.1 and 0.2: mean=0.15, std=0.05, Sharpe(rf=0)=3*sqrt(252).
	wealth := []float64{100, 110, 132}
	want := 3.0 * math.Sqrt(252)
	approx(t, "sharpe rf=0", Sharpe(wealth, 0), want)
	// Zero volatility -> 0.
	approx(t, "sharpe zero vol", Sharpe([]float64{100, 100, 100}, 0), 0)
	// Too short -> 0.
	approx(t, "sharpe short", Sharpe([]float64{100, 110}, 0), 0)
}

func TestSummarise(t *testing.T) {
	wealth := []float64{1000, 1100, 1320}
	s := Summarise(wealth, 1000, 0)
	approx(t, "cum return", s.CumulativeReturn, 0.32)
	approx(t, "max drawdown", s.MaxDrawdown, 0)
	approx(t, "volatility", s.AnnualVolatility, 0.05*math.Sqrt(252))
	approx(t, "sharpe", s.SharpeRatio, 3.0*math.Sqrt(252))
	approx(t, "final value", s.FinalValue, 1320)
	if s.Observations != 3 {
		t.Fatalf("expected 3 observations, got %d", s.Observations)
	}
}
