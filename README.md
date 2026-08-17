# goldalloc — Gold Asset Allocation Comparison Tool

`goldalloc` is a **local, deterministic, resumable** scientific-computing CLI
that compares two gold investment strategies — **dollar-cost averaging (DCA)**
and **lump-sum purchase** — over a daily gold price series. It does **not** use
any online data source and does **not** expose an HTTP service.

Given a CSV of daily gold prices and a set of investment parameters, it:

1. **Cleans** the data — drops missing/non-finite/non-positive prices, removes
   weekend (non-trading-day) rows, sorts, deduplicates, and flags abnormal
   day-over-day moves.
2. **Simulates** both strategies over the evaluation window, producing a
   per-day ledger (contributions, shares, market value, cash, total wealth).
3. **Computes** cumulative return, maximum drawdown, annualised volatility and
   the Sharpe ratio for each strategy.
4. **Reports** a per-period detail table, a metrics comparison table and a
   plain-language allocation conclusion.

## Reproducibility & resumability

- **Deterministic:** identical inputs always produce byte-identical reports.
  All sorting is stable, all iteration is ordered, and no randomness or wall
  clock value influences the computed results.
- **Resumable:** each pipeline stage (clean → DCA → lump → metrics → report)
  is checkpointed to a JSON file (`-checkpoint-dir`). If a run is interrupted,
  re-running resumes from the last completed stage. A cryptographic hash of
  the input file plus computation-relevant flags invalidates stale state, so
  resuming only ever reuses state produced from **identical** inputs.

## Usage

```bash
go run ./cmd/goldalloc \
  -input examples/sample.csv \
  -start 2024-01-02 -end 2024-03-11 \
  -dca-amount 1000 -dca-frequency monthly \
  -lump-amount 3000 \
  -risk-free 0.02 \
  -max-day-change 0.25 \
  -output report.txt
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-input` | *(required)* | Path to the price CSV (`date,price`, optional header). |
| `-start` | *(required)* | Window start date `YYYY-MM-DD` (inclusive). |
| `-end` | `""` | Window end date `YYYY-MM-DD` (inclusive). |
| `-hold-days` | `0` | Expected holding period in calendar days; overrides `-end` when `> 0`. |
| `-dca-amount` | `0` | Cash invested on each scheduled DCA date. |
| `-dca-frequency` | `monthly` | DCA cadence: `daily` \| `weekly` \| `monthly`. |
| `-lump-amount` | `0` | Cash invested once on the first trading day. |
| `-risk-free` | `0.0` | Annual risk-free rate as a fraction (e.g. `0.02`). |
| `-max-day-change` | `0.25` | Drop day-over-day moves larger than this fraction; `0` disables. |
| `-output` | `""` | Write the report to this path instead of stdout. |
| `-checkpoint-dir` | `.goldalloc-checkpoint` | Directory for resumable checkpoint state. |
| `-resume` | `true` | Resume from checkpoint when the input hash matches. |

At least one of `-dca-amount` or `-lump-amount` must be `> 0`. The sample
compares a monthly DCA of 1000 against a single 3000 purchase.

### Strategy model

- **DCA** reserves the full planned budget (`amount × scheduled investments`)
  as cash up front and deploys it on schedule (daily = every trading day,
  weekly = first trading day of each ISO week, monthly = first trading day of
  each month). Uninvested cash stays aside, so the wealth series reflects the
  real cash-drag risk profile of a phased entry.
- **Lump sum** deploys all capital on the first trading day; the wealth series
  carries the full price risk from day one.
- **Metrics** use the total-wealth series: cumulative return =
  `(final − cost)/cost`; max drawdown is the largest peak-to-trough decline;
  volatility is the annualised (`√252`) population std of daily returns;
  Sharpe is `(annualised mean return − risk-free)/annualised volatility`.

## Input / Output

- **Input:** a CSV with two columns `date,price` (`YYYY-MM-DD`, decimal price).
  A header row is optional and auto-detected. See `examples/sample.csv`.
- **Output:** a plain-text report containing the data-cleaning summary, a
  per-period detail table, the metrics comparison table, and the conclusion.

## Testing

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

The suite covers normal paths, error paths (degenerate/empty/invalid input),
state transitions and resumability through the checkpoint manager, idempotency
(re-identical results), and concurrent checkpoint access. No test depends on a
running external service.

## Docker

The image is built from `golang:1.26-bookworm` (no `latest`) and runs on a
distroless static base that contains only the executable and sample data. It
supports multi-platform builds for `amd64` and `arm64`.

```bash
# Build for the host platform (default amd64)
docker build -t goldalloc .

# Run the comparison over the bundled sample data; mount a writable directory
# so the checkpoint can be persisted.
docker run --rm -v "$PWD/out:/out" goldalloc \
  -input /goldalloc/examples/sample.csv \
  -start 2024-01-02 -end 2024-03-11 \
  -dca-amount 1000 -dca-frequency monthly \
  -lump-amount 3000 \
  -risk-free 0.02 \
  -checkpoint-dir /out/checkpoint \
  -output /out/report.txt
```

Multi-platform build (requires buildx):

```bash
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t goldalloc:multi --push .
```
