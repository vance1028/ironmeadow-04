// Package config parses and validates the command-line configuration of the
// gold allocation comparison tool.
package config

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"goldalloc/internal/strategy"
)

// Config is the validated runtime configuration.
type Config struct {
	InputPath     string
	OutputPath    string
	CheckpointDir string
	Resume        bool
	Start         time.Time
	End           time.Time
	HoldDays      int
	DCAAmount     float64
	DCAFrequency  string
	LumpAmount    float64
	RiskFreeRate  float64
	MaxDayChange  float64
}

// Parse parses the supplied arguments (without the program name) into a
// validated Config. It uses a private FlagSet so the function is safe to call
// from tests without touching global state or calling os.Exit.
func Parse(args []string) (Config, error) {
	var c Config
	fs := flag.NewFlagSet("goldalloc", flag.ContinueOnError)
	fs.StringVar(&c.InputPath, "input", "", "path to the price CSV (date,price)")
	fs.StringVar(&c.OutputPath, "output", "", "path to write the report (default stdout)")
	fs.StringVar(&c.CheckpointDir, "checkpoint-dir", ".goldalloc-checkpoint", "directory for resumable checkpoint state")
	fs.BoolVar(&c.Resume, "resume", true, "resume from checkpoint when input hash matches")
	start := fs.String("start", "", "window start date YYYY-MM-DD (inclusive)")
	end := fs.String("end", "", "window end date YYYY-MM-DD (inclusive)")
	fs.IntVar(&c.HoldDays, "hold-days", 0, "expected holding period in calendar days; overrides -end when > 0")
	fs.Float64Var(&c.DCAAmount, "dca-amount", 0, "cash invested on each scheduled DCA date")
	fs.StringVar(&c.DCAFrequency, "dca-frequency", "monthly", "DCA cadence: daily|weekly|monthly")
	fs.Float64Var(&c.LumpAmount, "lump-amount", 0, "cash invested once on the first trading day")
	fs.Float64Var(&c.RiskFreeRate, "risk-free", 0.0, "annual risk-free rate as a fraction (e.g. 0.02)")
	fs.Float64Var(&c.MaxDayChange, "max-day-change", 0.25, "drop day-over-day moves larger than this fraction (0 disables)")
	if err := fs.Parse(args); err != nil {
		return c, err
	}

	if err := c.parseDates(*start, *end); err != nil {
		return c, err
	}
	return c, c.Validate()
}

func (c *Config) parseDates(start, end string) error {
	if start == "" {
		return errors.New("-start is required (YYYY-MM-DD)")
	}
	s, err := time.Parse("2006-01-02", start)
	if err != nil {
		return fmt.Errorf("invalid -start %q: %w", start, err)
	}
	c.Start = s
	if end != "" {
		e, err := time.Parse("2006-01-02", end)
		if err != nil {
			return fmt.Errorf("invalid -end %q: %w", end, err)
		}
		c.End = e
	}
	return nil
}

// Validate checks the parsed configuration for business-rule violations.
func (c Config) Validate() error {
	if c.InputPath == "" {
		return errors.New("-input is required")
	}
	if c.DCAAmount <= 0 && c.LumpAmount <= 0 {
		return errors.New("at least one of -dca-amount or -lump-amount must be > 0")
	}
	if c.DCAAmount > 0 {
		if _, err := strategy.ParseFrequency(c.DCAFrequency); err != nil {
			return err
		}
	}
	if c.HoldDays <= 0 && c.End.IsZero() {
		return errors.New("either -end or -hold-days (>0) is required")
	}
	if !c.End.IsZero() && !c.Start.IsZero() && c.End.Before(c.Start) {
		return fmt.Errorf("-end (%s) is before -start (%s)", c.End.Format("2006-01-02"), c.Start.Format("2006-01-02"))
	}
	if c.MaxDayChange < 0 {
		return errors.New("-max-day-change must be >= 0")
	}
	if c.RiskFreeRate < 0 {
		return errors.New("-risk-free must be >= 0")
	}
	return nil
}

// ToParameters converts the validated config into strategy.Parameters used by
// the computation core.
func (c Config) ToParameters() (strategy.Parameters, error) {
	freq, err := strategy.ParseFrequency(c.DCAFrequency)
	if err != nil {
		return strategy.Parameters{}, err
	}
	return strategy.Parameters{
		Start:        c.Start,
		End:          c.End,
		HoldDays:     c.HoldDays,
		DCAAmount:    c.DCAAmount,
		DCAFrequency: freq,
		LumpAmount:   c.LumpAmount,
		RiskFreeRate: c.RiskFreeRate,
	}, nil
}
