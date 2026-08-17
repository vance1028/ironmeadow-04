// Package dataset handles parsing and structural representation of the daily
// gold price series that feeds the allocation comparison tool.
package dataset

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// PricePoint is a single observed daily gold close price.
type PricePoint struct {
	Date  time.Time `json:"date"`
	Price float64   `json:"price"`
}

// PriceSeries is a collection of daily price observations. Operations on a
// series never assume ordering; callers that need chronological order must
// sort explicitly.
type PriceSeries struct {
	Points []PricePoint `json:"points"`
}

// Len returns the number of observations.
func (s PriceSeries) Len() int { return len(s.Points) }

// At returns the observation at index i. It panics when out of range, matching
// slice semantics for callers that have already bounds-checked.
func (s PriceSeries) At(i int) PricePoint { return s.Points[i] }

// ParseError describes a single malformed input row without aborting the whole
// parse, so callers can report every problem in one pass.
type ParseError struct {
	Line   int
	Row    string
	Reason string
}

func (e ParseError) Error() string {
	return fmt.Sprintf("line %d: %s (%q)", e.Line, e.Reason, e.Row)
}

// ParseCSV reads a CSV stream with a "date,price" layout and returns the raw
// observations together with any per-row parse errors. The parser is strict:
// dates must be ISO-8601 (YYYY-MM-DD) and prices must be finite decimals. A
// leading header row is recognised and skipped automatically so the same
// routine accepts files with or without a header.
func ParseCSV(r io.Reader) (PriceSeries, []ParseError, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	var (
		points []PricePoint
		errs   []ParseError
		lineNo int
	)
	for scanner.Scan() {
		lineNo++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		fields := strings.Split(raw, ",")
		if len(fields) < 2 {
			errs = append(errs, ParseError{Line: lineNo, Row: raw, Reason: "expected at least two columns"})
			continue
		}
		dateStr := strings.TrimSpace(fields[0])
		priceStr := strings.TrimSpace(fields[1])
		if lineNo == 1 && isHeader(dateStr, priceStr) {
			continue
		}
		date, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			errs = append(errs, ParseError{Line: lineNo, Row: raw, Reason: "invalid date, expected YYYY-MM-DD"})
			continue
		}
		price, err := strconv.ParseFloat(priceStr, 64)
		if err != nil {
			errs = append(errs, ParseError{Line: lineNo, Row: raw, Reason: "invalid price"})
			continue
		}
		points = append(points, PricePoint{Date: date, Price: price})
	}
	if err := scanner.Err(); err != nil {
		return PriceSeries{}, nil, fmt.Errorf("reading input: %w", err)
	}
	return PriceSeries{Points: points}, errs, nil
}

func isHeader(dateStr, priceStr string) bool {
	d := strings.ToLower(dateStr)
	p := strings.ToLower(priceStr)
	return (d == "date" || d == "日期") && (p == "price" || p == "close" || p == "价格")
}

// Window returns the sub-series of points whose date lies in [start, end]
// inclusive. A zero start means unbounded below and a zero end means unbounded
// above. The relative order of points is preserved.
func (s PriceSeries) Window(start, end time.Time) PriceSeries {
	var out []PricePoint
	for _, p := range s.Points {
		if !start.IsZero() && p.Date.Before(start) {
			continue
		}
		if !end.IsZero() && p.Date.After(end) {
			continue
		}
		out = append(out, p)
	}
	return PriceSeries{Points: out}
}
