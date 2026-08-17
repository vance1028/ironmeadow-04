// Command goldalloc compares dollar-cost-averaging and lump-sum gold
// investment strategies over a daily price series. It is a fully local,
// deterministic, resumable scientific-computing tool: it does not fetch any
// online data and writes a single plain-text report.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	"goldalloc/internal/checkpoint"
	"goldalloc/internal/config"
	"goldalloc/internal/dataset"
	"goldalloc/internal/metrics"
	"goldalloc/internal/report"
	"goldalloc/internal/strategy"
)

func main() {
	cfg, err := config.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "goldalloc:", err)
		os.Exit(2)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "goldalloc:", err)
		os.Exit(1)
	}
}

func run(cfg config.Config) error {
	inputBytes, err := os.ReadFile(cfg.InputPath)
	if err != nil {
		return fmt.Errorf("reading input: %w", err)
	}
	inputHash := hashInput(inputBytes, cfg)

	out := os.Stdout
	if cfg.OutputPath != "" {
		f, err := os.Create(cfg.OutputPath)
		if err != nil {
			return fmt.Errorf("opening output: %w", err)
		}
		defer f.Close()
		out = f
	}

	mgr, err := checkpoint.NewManager(cfg.CheckpointDir)
	if err != nil {
		return err
	}
	state, err := mgr.Load()
	if err != nil {
		return err
	}
	if !cfg.Resume || state.InputHash != inputHash {
		state.Reset(inputHash)
	}

	// Stage 1: clean.
	cleaned, crep, err := stageClean(state, mgr, inputBytes, cfg)
	if err != nil {
		return err
	}

	params, err := cfg.ToParameters()
	if err != nil {
		return err
	}
	days, err := strategy.PrepareWindow(cleaned, params)
	if err != nil {
		return err
	}

	// Stage 2: DCA.
	dcaLedger, err := stageDCA(state, mgr, days, params)
	if err != nil {
		return err
	}
	// Stage 3: lump sum.
	lumpLedger, err := stageLump(state, mgr, days, params)
	if err != nil {
		return err
	}

	// Stage 4: metrics.
	dcaSum := metrics.Summarise(dcaLedger.WealthSeries(), dcaLedger.TotalCost(), params.RiskFreeRate)
	lumpSum := metrics.Summarise(lumpLedger.WealthSeries(), lumpLedger.TotalCost(), params.RiskFreeRate)
	state.Mark(checkpoint.StageMetrics)
	if err := mgr.Save(state); err != nil {
		return err
	}

	// Stage 5: report.
	start, end := windowBounds(days)
	if err := report.Write(out, report.Comparison{
		Start:       start,
		End:         end,
		CleanReport: crep,
		DCA:         dcaLedger,
		Lump:        lumpLedger,
		DCASummary:  dcaSum,
		LumpSummary: lumpSum,
		RiskFree:    cfg.RiskFreeRate,
	}); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}
	state.Mark(checkpoint.StageReport)
	_ = mgr.Save(state)
	return nil
}

func stageClean(state *checkpoint.State, mgr *checkpoint.Manager, inputBytes []byte, cfg config.Config) (dataset.PriceSeries, dataset.CleanReport, error) {
	if state.IsComplete(checkpoint.StageClean) && state.Cleaned != nil {
		cleaned := *state.Cleaned
		var crep dataset.CleanReport
		if state.CleanReport != nil {
			crep = *state.CleanReport
		}
		return cleaned, crep, nil
	}
	series, parseErrs, err := dataset.ParseCSV(bytes.NewReader(inputBytes))
	if err != nil {
		return dataset.PriceSeries{}, dataset.CleanReport{}, err
	}
	if len(series.Points) == 0 {
		return dataset.PriceSeries{}, dataset.CleanReport{}, fmt.Errorf("input contains no parseable rows; %d row error(s)", len(parseErrs))
	}
	cleaned, crep, err := dataset.Clean(series, dataset.CleanOptions{MaxDayChange: cfg.MaxDayChange})
	if err != nil {
		return dataset.PriceSeries{}, crep, err
	}
	state.Cleaned = &cleaned
	state.CleanReport = &crep
	state.Mark(checkpoint.StageClean)
	if err := mgr.Save(state); err != nil {
		return dataset.PriceSeries{}, crep, err
	}
	return cleaned, crep, nil
}

func stageDCA(state *checkpoint.State, mgr *checkpoint.Manager, days []dataset.PricePoint, params strategy.Parameters) (strategy.Ledger, error) {
	if state.IsComplete(checkpoint.StageDCA) && state.DCA != nil {
		return *state.DCA, nil
	}
	ledger := strategy.RunDCA(days, params)
	if len(ledger.Records) == 0 && params.DCAAmount > 0 {
		return strategy.Ledger{}, errors.New("DCA produced no records; check the window and amount")
	}
	state.DCA = &ledger
	state.Mark(checkpoint.StageDCA)
	if err := mgr.Save(state); err != nil {
		return strategy.Ledger{}, err
	}
	return ledger, nil
}

func stageLump(state *checkpoint.State, mgr *checkpoint.Manager, days []dataset.PricePoint, params strategy.Parameters) (strategy.Ledger, error) {
	if state.IsComplete(checkpoint.StageLump) && state.Lump != nil {
		return *state.Lump, nil
	}
	ledger := strategy.RunLumpSum(days, params)
	if len(ledger.Records) == 0 && params.LumpAmount > 0 {
		return strategy.Ledger{}, errors.New("lump-sum produced no records; check the window and amount")
	}
	state.Lump = &ledger
	state.Mark(checkpoint.StageLump)
	if err := mgr.Save(state); err != nil {
		return strategy.Ledger{}, err
	}
	return ledger, nil
}

func windowBounds(days []dataset.PricePoint) (time.Time, time.Time) {
	if len(days) == 0 {
		return time.Time{}, time.Time{}
	}
	return days[0].Date, days[len(days)-1].Date
}

// hashInput folds the raw input bytes and the computation-relevant config
// fields into a single digest. A mismatched digest invalidates any prior
// checkpoint, guaranteeing that resuming only ever reuses state that was
// produced from identical inputs.
func hashInput(inputBytes []byte, cfg config.Config) string {
	h := sha256.New()
	h.Write(inputBytes)
	fmt.Fprintf(h, "start=%s|end=%s|hold=%d|dca=%g|freq=%s|lump=%g|rf=%g|mdc=%g",
		cfg.Start.Format("2006-01-02"), cfg.End.Format("2006-01-02"), cfg.HoldDays,
		cfg.DCAAmount, cfg.DCAFrequency, cfg.LumpAmount, cfg.RiskFreeRate, cfg.MaxDayChange)
	return hex.EncodeToString(h.Sum(nil))
}

// Ensure io is referenced even if output path handling grows.
