// Package strategy implements the dollar-cost-averaging and lump-sum
// investment strategies over a cleaned price series and produces a per-day
// ledger that the metrics and report packages consume.
package strategy

import (
	"errors"
	"fmt"
	"time"

	"goldalloc/internal/dataset"
)

// DCAFrequency controls how often the dollar-cost-averaging plan invests.
type DCAFrequency string

const (
	FrequencyDaily   DCAFrequency = "daily"
	FrequencyWeekly  DCAFrequency = "weekly"
	FrequencyMonthly DCAFrequency = "monthly"
)

// ParseFrequency validates and normalises a frequency string.
func ParseFrequency(s string) (DCAFrequency, error) {
	switch DCAFrequency(s) {
	case FrequencyDaily, FrequencyWeekly, FrequencyMonthly:
		return DCAFrequency(s), nil
	default:
		return "", fmt.Errorf("invalid DCA frequency %q (want daily|weekly|monthly)", s)
	}
}

// Parameters describes the investment configuration shared by both strategies.
type Parameters struct {
	Start        time.Time // inclusive window start
	End          time.Time // inclusive window end (zero if HoldDays used)
	HoldDays     int       // expected holding period in calendar days; overrides End when > 0
	DCAAmount    float64   // cash invested on each scheduled DCA date
	DCAFrequency DCAFrequency
	LumpAmount   float64 // cash invested once on the first trading day
	RiskFreeRate float64 // annualised risk-free rate used by the Sharpe ratio
}

// Record is the per-trading-day state of a strategy.
type Record struct {
	Date         time.Time `json:"date"`
	Price        float64   `json:"price"`
	Contribution float64   `json:"contribution"` // cash invested on this day
	SharesBought float64   `json:"shares_bought"`
	SharesHeld   float64   `json:"shares_held"` // cumulative shares after this day
	CostBasis    float64   `json:"cost_basis"`  // cumulative cash invested after this day
	MarketValue  float64   `json:"market_value"`
	Cash         float64   `json:"cash"`         // uninvested budget kept aside
	TotalWealth  float64   `json:"total_wealth"` // MarketValue + Cash
}

// Ledger is the full per-day evolution of a single strategy.
type Ledger struct {
	Name    string   `json:"name"`
	Records []Record `json:"records"`
}

// TotalCost returns the cumulative cash invested by the strategy.
func (l Ledger) TotalCost() float64 {
	if len(l.Records) == 0 {
		return 0
	}
	return l.Records[len(l.Records)-1].CostBasis
}

// FinalWealth returns the total wealth on the last day.
func (l Ledger) FinalWealth() float64 {
	if len(l.Records) == 0 {
		return 0
	}
	return l.Records[len(l.Records)-1].TotalWealth
}

// WealthSeries returns the total-wealth time series used for return, drawdown
// and volatility computation.
func (l Ledger) WealthSeries() []float64 {
	out := make([]float64, len(l.Records))
	for i, r := range l.Records {
		out[i] = r.TotalWealth
	}
	return out
}

// PrepareWindow extracts the trading days that fall inside the configured
// evaluation window from a cleaned series and validates that enough remain for
// a meaningful comparison.
func PrepareWindow(cleaned dataset.PriceSeries, p Parameters) ([]dataset.PricePoint, error) {
	if len(cleaned.Points) == 0 {
		return nil, ErrEmptyWindow
	}
	start := p.Start
	end := p.End
	if p.HoldDays > 0 {
		end = start.AddDate(0, 0, p.HoldDays)
	}
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		return nil, fmt.Errorf("window end %s is before start %s", end.Format("2006-01-02"), start.Format("2006-01-02"))
	}
	windowed := cleaned.Window(start, end).Points
	if len(windowed) < 2 {
		return nil, fmt.Errorf("insufficient data in window [%s, %s]: %d points (need >= 2)",
			start.Format("2006-01-02"), end.Format("2006-01-02"), len(windowed))
	}
	return windowed, nil
}

// ErrEmptyWindow is returned when the configured window contains no data.
var ErrEmptyWindow = errors.New("evaluation window contains no data")

// dcaSchedule returns the set of indices (into the sorted day slice) on which a
// DCA investment is made. The schedule is deterministic for a given series and
// frequency: daily invests every day, weekly on the first trading day of each
// ISO week, monthly on the first trading day of each calendar month.
func dcaSchedule(days []dataset.PricePoint, freq DCAFrequency) map[int]bool {
	invest := make(map[int]bool)
	lastWeek := 0
	lastMonth := 0
	for i, d := range days {
		y, m := d.Date.Year(), int(d.Date.Month())
		switch freq {
		case FrequencyDaily:
			invest[i] = true
		case FrequencyWeekly:
			wy, wk := d.Date.ISOWeek()
			key := wy*100 + wk
			if key != lastWeek {
				invest[i] = true
				lastWeek = key
			}
		case FrequencyMonthly:
			key := y*100 + m
			if key != lastMonth {
				invest[i] = true
				lastMonth = key
			}
		}
	}
	return invest
}

// RunDCA simulates a dollar-cost-averaging plan. The full planned budget
// (amount * number of scheduled investments) is reserved as cash up front and
// deployed on schedule; uninvested cash stays aside so the resulting wealth
// series reflects the real cash-drag risk profile of a phased entry.
func RunDCA(days []dataset.PricePoint, p Parameters) Ledger {
	if len(days) == 0 || p.DCAAmount <= 0 {
		return Ledger{Name: "DCA", Records: nil}
	}
	sched := dcaSchedule(days, p.DCAFrequency)
	budget := p.DCAAmount * float64(len(sched))
	if budget <= 0 {
		return Ledger{Name: "DCA", Records: nil}
	}
	records := make([]Record, 0, len(days))
	var shares, cost float64
	for i, d := range days {
		var contrib, bought float64
		if sched[i] {
			contrib = p.DCAAmount
			bought = contrib / d.Price
			shares += bought
			cost += contrib
		}
		mv := shares * d.Price
		cash := budget - cost
		records = append(records, Record{
			Date:         d.Date,
			Price:        d.Price,
			Contribution: contrib,
			SharesBought: bought,
			SharesHeld:   shares,
			CostBasis:    cost,
			MarketValue:  mv,
			Cash:         cash,
			TotalWealth:  mv + cash,
		})
	}
	return Ledger{Name: "DCA", Records: records}
}

// RunLumpSum simulates a single purchase on the first trading day of the
// window. All capital is deployed immediately, so the wealth series equals the
// market value of the holding and carries the full price risk from day one.
func RunLumpSum(days []dataset.PricePoint, p Parameters) Ledger {
	if len(days) == 0 || p.LumpAmount <= 0 {
		return Ledger{Name: "LumpSum", Records: nil}
	}
	shares := p.LumpAmount / days[0].Price
	records := make([]Record, 0, len(days))
	for i, d := range days {
		var contrib float64
		if i == 0 {
			contrib = p.LumpAmount
		}
		mv := shares * d.Price
		records = append(records, Record{
			Date:         d.Date,
			Price:        d.Price,
			Contribution: contrib,
			SharesBought: shares,
			SharesHeld:   shares,
			CostBasis:    p.LumpAmount,
			MarketValue:  mv,
			Cash:         0,
			TotalWealth:  mv,
		})
	}
	return Ledger{Name: "LumpSum", Records: records}
}
