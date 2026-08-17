// Package metrics computes the headline performance statistics for a strategy
// ledger: cumulative return, maximum drawdown, annualised volatility and the
// Sharpe ratio.
//
// All routines operate on plain float64 slices and use deterministic,
// single-pass algorithms so that identical inputs always yield identical
// outputs across runs.
package metrics

import "math"

// TradingDaysPerYear is the annualisation factor used to scale daily
// statistics. 252 is the convention for gold/equity daily series.
const TradingDaysPerYear = 252

// Summary holds the four headline metrics for a single strategy.
type Summary struct {
	CumulativeReturn float64 `json:"cumulative_return"`
	MaxDrawdown      float64 `json:"max_drawdown"`
	AnnualVolatility float64 `json:"annual_volatility"`
	SharpeRatio      float64 `json:"sharpe_ratio"`
	FinalValue       float64 `json:"final_value"`
	TotalCost        float64 `json:"total_cost"`
	Observations     int     `json:"observations"`
}

// CumulativeReturn computes (finalWealth - totalCost) / totalCost. It returns
// 0 when the cost basis is non-positive or the series is empty, which keeps
// downstream reporting stable for degenerate inputs.
func CumulativeReturn(wealth []float64, totalCost float64) float64 {
	if len(wealth) == 0 || totalCost <= 0 {
		return 0
	}
	return (wealth[len(wealth)-1] - totalCost) / totalCost
}

// MaxDrawdown returns the largest peak-to-trough decline of the wealth series
// expressed as a fraction in [0, 1]. A non-positive or empty series yields 0.
func MaxDrawdown(wealth []float64) float64 {
	if len(wealth) == 0 {
		return 0
	}
	peak := wealth[0]
	maxDD := 0.0
	for _, w := range wealth {
		if w > peak {
			peak = w
		}
		if peak > 0 {
			if dd := (peak - w) / peak; dd > maxDD {
				maxDD = dd
			}
		}
	}
	return maxDD
}

// DailyReturns derives the period-over-period return series from a wealth
// series, skipping any non-positive preceding value to avoid divide-by-zero
// distortions.
func DailyReturns(wealth []float64) []float64 {
	if len(wealth) < 2 {
		return nil
	}
	out := make([]float64, 0, len(wealth)-1)
	for i := 1; i < len(wealth); i++ {
		prev := wealth[i-1]
		if prev <= 0 {
			continue
		}
		out = append(out, wealth[i]/prev-1)
	}
	return out
}

// meanStd computes the population mean and standard deviation in a single pass.
func meanStd(xs []float64) (mean, std float64) {
	n := float64(len(xs))
	if n == 0 {
		return 0, 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	mean = sum / n
	var ss float64
	for _, x := range xs {
		d := x - mean
		ss += d * d
	}
	std = math.Sqrt(ss / n)
	return mean, std
}

// AnnualVolatility annualises the population standard deviation of daily
// returns by sqrt(252). Returns 0 when fewer than two returns are available.
func AnnualVolatility(wealth []float64) float64 {
	r := DailyReturns(wealth)
	if len(r) < 2 {
		return 0
	}
	_, sd := meanStd(r)
	return sd * math.Sqrt(TradingDaysPerYear)
}

// Sharpe computes (annualisedMeanReturn - riskFree) / annualisedVolatility
// using daily returns. A zero-volatility or too-short series returns 0. The
// risk-free rate is expressed as an annualised fraction (e.g. 0.02 for 2%).
func Sharpe(wealth []float64, riskFree float64) float64 {
	r := DailyReturns(wealth)
	if len(r) < 2 {
		return 0
	}
	mean, sd := meanStd(r)
	if sd == 0 {
		return 0
	}
	annReturn := mean * TradingDaysPerYear
	annVol := sd * math.Sqrt(TradingDaysPerYear)
	return (annReturn - riskFree) / annVol
}

// Summarise computes the full Summary for a strategy given its wealth series,
// total invested cost and annual risk-free rate.
func Summarise(wealth []float64, totalCost, riskFree float64) Summary {
	final := 0.0
	if len(wealth) > 0 {
		final = wealth[len(wealth)-1]
	}
	return Summary{
		CumulativeReturn: CumulativeReturn(wealth, totalCost),
		MaxDrawdown:      MaxDrawdown(wealth),
		AnnualVolatility: AnnualVolatility(wealth),
		SharpeRatio:      Sharpe(wealth, riskFree),
		FinalValue:       final,
		TotalCost:        totalCost,
		Observations:     len(wealth),
	}
}
