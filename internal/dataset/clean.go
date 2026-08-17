package dataset

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

// CleanOptions controls the data-cleaning pipeline.
type CleanOptions struct {
	// MaxDayChange is the maximum allowed absolute day-over-day relative
	// change. Observations whose change against the last kept point exceeds
	// this threshold are treated as anomalies and dropped. A value <= 0
	// disables the anomaly check.
	MaxDayChange float64
}

// CleanReport summarises the outcome of cleaning. Every counter is
// deterministic for a given input and option set.
type CleanReport struct {
	ParsedRows         int `json:"parsed_rows"`
	RemovedNonPositive int `json:"removed_non_positive"` // price <= 0 or non-finite
	RemovedNonTrading  int `json:"removed_non_trading"`  // weekend (no gold fix)
	Deduplicated       int `json:"deduplicated"`         // duplicate dates collapsed
	RemovedAnomaly     int `json:"removed_anomaly"`      // day-over-day spike
	Kept               int `json:"kept"`
}

// Clean runs the full cleaning pipeline over a raw parsed series and returns a
// chronologically sorted, deduplicated, validated series plus a report.
//
// The pipeline order is intentional: invalid prices are dropped first so they
// cannot poison the weekend filter or the anomaly detector; the series is then
// sorted and deduplicated so the anomaly detector always compares against the
// last legitimately kept observation.
func Clean(in PriceSeries, opts CleanOptions) (PriceSeries, CleanReport, error) {
	var rep CleanReport
	rep.ParsedRows = len(in.Points)

	// Step 1: drop non-positive or non-finite prices.
	step1 := make([]PricePoint, 0, len(in.Points))
	for _, p := range in.Points {
		if math.IsNaN(p.Price) || math.IsInf(p.Price, 0) || p.Price <= 0 {
			rep.RemovedNonPositive++
			continue
		}
		step1 = append(step1, p)
	}

	// Step 2: drop weekends. Gold fixes are not published on Saturdays or
	// Sundays; any such row is a non-trading-day record and is removed.
	step2 := make([]PricePoint, 0, len(step1))
	for _, p := range step1 {
		wd := p.Date.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			rep.RemovedNonTrading++
			continue
		}
		step2 = append(step2, p)
	}

	// Step 3: stable sort by date so deduplication and anomaly detection are
	// order-independent.
	sort.SliceStable(step2, func(i, j int) bool {
		return step2[i].Date.Before(step2[j].Date)
	})

	// Step 4: collapse duplicate dates, keeping the last occurrence (treated as
	// the most recent correction).
	step4 := make([]PricePoint, 0, len(step2))
	for _, p := range step2 {
		if n := len(step4); n > 0 && step4[n-1].Date.Equal(p.Date) {
			step4[n-1] = p
			rep.Deduplicated++
			continue
		}
		step4 = append(step4, p)
	}

	// Step 5: anomaly detection against the last kept point.
	out := make([]PricePoint, 0, len(step4))
	for _, p := range step4 {
		if len(out) > 0 && opts.MaxDayChange > 0 {
			prev := out[len(out)-1].Price
			if prev > 0 {
				change := math.Abs(p.Price-prev) / prev
				if change > opts.MaxDayChange {
					rep.RemovedAnomaly++
					continue
				}
			}
		}
		out = append(out, p)
	}

	rep.Kept = len(out)
	if rep.Kept < 2 {
		return PriceSeries{}, rep, fmt.Errorf(
			"insufficient data after cleaning: kept %d rows (need >= 2); "+
				"parsed=%d non_positive=%d non_trading=%d duplicate=%d anomaly=%d",
			rep.Kept, rep.ParsedRows, rep.RemovedNonPositive, rep.RemovedNonTrading,
			rep.Deduplicated, rep.RemovedAnomaly)
	}
	return PriceSeries{Points: out}, rep, nil
}

// ErrEmptySeries is returned when an operation receives a series with no
// usable points.
var ErrEmptySeries = errors.New("empty price series")
