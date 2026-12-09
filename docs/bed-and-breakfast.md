# Bed and breakfast rule

How the parser applies the Irish CGT loss restriction for shares rebought within 4 weeks of a loss sale (TCA 1997 s.581(3), statute text checked against the charteredaccountants.ie copy). The rule is quoted from Revenue in the [README](../README.md#explanation). This is a best-effort implementation, not tax advice.

## The rule

If you sell shares at a loss and buy shares of the same class within 4 weeks after that sale, the loss on the rebought quantity can only be offset against a gain on disposing of those rebought shares. The rest of the loss stays a general allowable loss.

## How the parser applies it

- Each buy lot a sale is matched to (FIFO/LIFO) is a separate disposal. Gains and losses are not netted across lots, so a loss lot is pending and can be restricted even if the same sale also gained on another lot.
- A lot sold at a loss stays pending for 4 weeks (28 days counted in calendar days, UTC, bounds inclusive, the same window as the LIFO rule). Same-day rebuys after the sale count: s.580 only sets FIFO and is subject to s.581, so there is no separate same-day rule.
- A later buy of the same ticker inside that window is matched to pending losses, oldest first, share for share. The restricted amount is the loss in proportion to the matched shares.
- The restricted amount moves out of the sale year's `Profits` and `LossAggregates` and is reported in that year's `RestrictedLosses`.
- The matched shares carry the restricted amount as a balance. If a buy is only partly matched, the lot is split so only the matched shares carry it. The conversion fee is split in proportion.
- When those shares are sold at a gain, the balance offsets the gain, up to the size of the gain. The amount used counts as an allowable loss in the year of that sale.
- Any balance left when those shares are fully sold is forfeited and logged at `-v 1`.

Matching is by ticker, as the parser's proxy for "shares of the same class".

## Report fields

`Profits = ProfitAggregates + LossAggregates` holds for every year.

| Field | Meaning |
|---|---|
| `Profits` | Net chargeable gain: gains minus allowable losses |
| `ProfitAggregates` | Gross gains on lots sold at a gain |
| `LossAggregates` | Allowable losses: losses on lots sold at a loss plus restricted losses used against gains this year |
| `RestrictedLosses` | Losses from this year's sales that became restricted (negative) |
| `SaleAggregates` | Sale proceeds |

## Audit logs

All lines start with `bed and breakfast:`.

| Level | Events |
|---|---|
| `-v 1` | loss restricted to rebought shares; restricted loss offset against a gain; unused restricted loss forfeited |
| `-v 2` | loss pending (with window end); pending loss left after a match; window closed (unmatched part stays a general loss); lot split; lot sold without a gain, restricted loss kept |
| `-v 3` | each buy checked against pending losses; buy that precedes the loss sale; buy that carries no restriction |

## Decisions

1. **Pool, not pro rata.** The whole remaining balance on a lot can offset any gain on that lot, because the statute ties the loss to "the shares so acquired" collectively. A pro rata split per share would give a different result: in the chained-rebuys example below, 2024 profit would be €100 instead of €75.
2. **Report fields** as in the table above. This replaces the expectations in the old commented-out test (`LossAggregates -100` and `ProfitAggregates -100`), which could not both hold alongside `Profits 100`.
3. **Deduction year.** A restricted loss is deducted in the year the rebought shares are sold at a gain, not the year of the original loss.

## Worked examples

These are the test fixtures used by `TestProcessHistoryFileBedAndBreakfast` and `TestProcessAllHistoryFilesBedAndBreakfastAcrossYears` in `pkg/processor_test.go`. All amounts are in EUR, with no fees.

**Full rebuy** (`testdata-wash-sale.csv`)

- Buy 10 ABC123 at 50. Sell them at 40 for a loss of 100.
- Rebuy 10 at 45 five days later, so the whole loss of 100 is restricted to those 10 shares.
- Sell 10 REGULAR for a gain of 100. This gain cannot use the restricted loss.
- Sell the 10 rebought ABC123 at 54 for a gain of 90. The restricted loss offsets all 90, and the remaining 10 is forfeited.
- Result: `Profits` 100, `ProfitAggregates` 190, `LossAggregates` −90, `RestrictedLosses` −100, `SaleAggregates` 1540.

**Chained rebuys** (`testdata-wash-sale-complex.csv`)

- Sell 10 at a loss of 100. The rebuy of 10 at 45 takes on all 100.
- Sell 5 of those rebought shares (LIFO) at a loss of 25. That sale has no gain, so none of the 100 is used.
- Rebuy 10 at 50. Only 5 are matched to the loss of 25, so the lot is split into 5 restricted and 5 unrestricted shares.
- Sell 15 at 60 (FIFO), with these gains:
  - 75 on the first rebought lot, fully offset from its balance of 100. The remaining 25 is forfeited.
  - 50 on the restricted half of the split lot, of which 25 is offset.
  - 50 on the unrestricted half.
- Result: `Profits` 75, `ProfitAggregates` 175, `LossAggregates` −100, `RestrictedLosses` −125, `SaleAggregates` 1500.

**Partial rebuy** (`testdata-bed-and-breakfast-partial.csv`)

- Sell 100 for a loss of 200. Rebuy 40, so 40% of the loss (80) is restricted and 120 stays a general loss.
- Sell the 40 for a gain of 120, of which 80 is offset.
- Result: `Profits` −80, `ProfitAggregates` 120, `LossAggregates` −200, `RestrictedLosses` −80.

**Mixed lots in one sale** (`testdata-bed-and-breakfast-mixed-lots.csv`)

- Buy 10 at 50 and 10 at 30. Sell all 20 at 40: the first lot loses 100 and the second gains 100, so the sale nets to 0.
- Rebuy 20 at 40 four days later. The loss of 100 is restricted even though the sale netted to 0.
- Result: `Profits` 100, `ProfitAggregates` 100, `LossAggregates` 0, `RestrictedLosses` −100.

**Across years** (`testdata-bed-and-breakfast-2024.csv`, `testdata-bed-and-breakfast-2025.csv`)

- A loss of 100 on 2024-12-20 is restricted by a rebuy on 2025-01-05.
- In 2024: `Profits` 0, `RestrictedLosses` −100.
- In 2025: the rebought shares sell for a gain of 150, which the restricted loss reduces, giving `Profits` 50 and `LossAggregates` −100.

## Limitations

- **Late-period losses can change.** A loss sale in the last 4 weeks of the exported data can still become restricted once later trades are exported, so re-run when newer data is available. For example, the January to November figure for the 15 December payment can change if a December buy restricts a November loss.
- **Equal timestamps.** Rows are sorted by time before processing, so input order does not matter, except that rows with identical times keep their input order. A sale listed before its same-second buy would fail with "not enough shares".
- **Reports wait for all files.** Year summaries are built only after all history files are processed, because a rebuy in January can restrict a loss from December.

## Implementation plan

- [x] Task 1: Build the report after all files are processed (Size: S)
- [x] Task 2: Restrict losses on rebuys within 4 weeks, splitting lots where needed, and report `RestrictedLosses` (Size: M)
- [x] Task 3: Use restricted losses against gains on the rebought shares, and forfeit the remainder when the lot is empty (Size: M)
- [x] Task 4: Tests for the worked examples above. The existing tests are unchanged and still pass (Size: M)
