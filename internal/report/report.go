// Package report formats a strategy comparison into a deterministic, plain-text
// document: a per-period detail table, a headline metrics comparison and a
// plain-language allocation conclusion.
package report

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"goldalloc/internal/dataset"
	"goldalloc/internal/metrics"
	"goldalloc/internal/strategy"
)

// Comparison bundles everything the report needs to render.
type Comparison struct {
	Start, End  time.Time
	CleanReport dataset.CleanReport
	DCA         strategy.Ledger
	Lump        strategy.Ledger
	DCASummary  metrics.Summary
	LumpSummary metrics.Summary
	RiskFree    float64
}

// Write renders the full report to w.
func Write(w io.Writer, c Comparison) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintf(tw, "Gold Allocation Comparison\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "Window:\t%s .. %s\n", c.Start.Format("2006-01-02"), c.End.Format("2006-01-02")); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "Risk-free rate (annual):\t%.4f\n\n", c.RiskFree); err != nil {
		return err
	}

	if err := writeCleaning(tw, c.CleanReport); err != nil {
		return err
	}
	if err := writeDetail(tw, c); err != nil {
		return err
	}
	if err := writeMetrics(tw, c); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(tw, "\nConclusion:"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tw, "  %s\n", Conclude(c.DCASummary, c.LumpSummary)); err != nil {
		return err
	}
	return tw.Flush()
}

func writeCleaning(w io.Writer, r dataset.CleanReport) error {
	_, err := fmt.Fprintf(w, "Data cleaning:\tparsed=%d kept=%d non_positive=%d non_trading=%d duplicate=%d anomaly=%d\n\n",
		r.ParsedRows, r.Kept, r.RemovedNonPositive, r.RemovedNonTrading, r.Deduplicated, r.RemovedAnomaly)
	return err
}

func writeDetail(tw *tabwriter.Writer, c Comparison) error {
	if _, err := fmt.Fprintln(tw, "Per-period detail:"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(tw, "  date\tprice\tDCA_contrib\tDCA_shares\tDCA_wealth\tLump_wealth"); err != nil {
		return err
	}
	n := len(c.DCA.Records)
	if len(c.Lump.Records) > n {
		n = len(c.Lump.Records)
	}
	for i := 0; i < n; i++ {
		date := ""
		price := 0.0
		dContrib, dWealth := 0.0, 0.0
		lWealth := 0.0
		if i < len(c.DCA.Records) {
			r := c.DCA.Records[i]
			date = r.Date.Format("2006-01-02")
			price = r.Price
			dContrib = r.Contribution
			dWealth = r.TotalWealth
		}
		if i < len(c.Lump.Records) {
			r := c.Lump.Records[i]
			if date == "" {
				date = r.Date.Format("2006-01-02")
				price = r.Price
			}
			lWealth = r.TotalWealth
		}
		if _, err := fmt.Fprintf(tw, "  %s\t%.2f\t%.2f\t%.6f\t%.2f\t%.2f\n", date, price, dContrib, sharesAt(c.DCA, i), dWealth, lWealth); err != nil {
			return err
		}
	}
	return nil
}

// sharesAt returns the cumulative shares held by ledger l at index i, or 0.
func sharesAt(l strategy.Ledger, i int) float64 {
	if i < 0 || i >= len(l.Records) {
		return 0
	}
	return l.Records[i].SharesHeld
}

func writeMetrics(tw *tabwriter.Writer, c Comparison) error {
	if _, err := fmt.Fprintln(tw, "\nMetrics comparison:"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(tw, "  strategy\tcum_return\tmax_drawdown\tann_volatility\tsharpe\tfinal_value\ttotal_cost"); err != nil {
		return err
	}
	if err := writeRow(tw, c.DCA.Name, c.DCASummary); err != nil {
		return err
	}
	if err := writeRow(tw, c.Lump.Name, c.LumpSummary); err != nil {
		return err
	}
	return nil
}

func writeRow(tw *tabwriter.Writer, name string, s metrics.Summary) error {
	_, err := fmt.Fprintf(tw, "  %s\t%.4f\t%.4f\t%.4f\t%.4f\t%.2f\t%.2f\n",
		name, s.CumulativeReturn, s.MaxDrawdown, s.AnnualVolatility, s.SharpeRatio, s.FinalValue, s.TotalCost)
	return err
}

// Conclude produces a plain-language recommendation comparing the DCA and
// lump-sum summaries. It weighs return and risk together rather than picking a
// single metric, so ties and trade-offs are described honestly.
func Conclude(d, l metrics.Summary) string {
	dBetter := d.CumulativeReturn > l.CumulativeReturn
	dSafer := d.MaxDrawdown < l.MaxDrawdown
	switch {
	case dBetter && dSafer:
		return fmt.Sprintf("DCA dominates: higher cumulative return (%.2f%% vs %.2f%%) and smaller max drawdown (%.2f%% vs %.2f%%); prefer DCA for this window.",
			pct(d.CumulativeReturn), pct(l.CumulativeReturn), pct(d.MaxDrawdown), pct(l.MaxDrawdown))
	case !dBetter && !dSafer:
		return fmt.Sprintf("Lump-sum dominates: higher cumulative return (%.2f%% vs %.2f%%) and smaller max drawdown (%.2f%% vs %.2f%%); prefer lump-sum for this window.",
			pct(l.CumulativeReturn), pct(d.CumulativeReturn), pct(l.MaxDrawdown), pct(d.MaxDrawdown))
	case dBetter && !dSafer:
		return fmt.Sprintf("Trade-off: DCA returns more (%.2f%% vs %.2f%%) but lump-sum draws down less (%.2f%% vs %.2f%%); choose DCA if you accept the extra risk for return, lump-sum for capital preservation.",
			pct(d.CumulativeReturn), pct(l.CumulativeReturn), pct(d.MaxDrawdown), pct(l.MaxDrawdown))
	default:
		return fmt.Sprintf("Trade-off: lump-sum returns more (%.2f%% vs %.2f%%) but DCA draws down less (%.2f%% vs %.2f%%); choose DCA for lower risk, lump-sum if you can tolerate the drawdown for higher return.",
			pct(l.CumulativeReturn), pct(d.CumulativeReturn), pct(d.MaxDrawdown), pct(l.MaxDrawdown))
	}
}

func pct(x float64) float64 { return x * 100 }
