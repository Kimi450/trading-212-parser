# Bed and breakfast branch: review and follow-up changes

This document records the review of the `bnb` branch against Irish CGT law and the changes made afterwards, so the reasoning survives outside chat history and commit messages. All examples use the repository's test fixtures in `test-data/`. No personal trading data appears here. Not tax advice.

## Scope

- Review whether the branch applies the ring-fence mechanism of TCA 1997 s.581(3) correctly.
- Fix the gaps found, each in an independent commit with a failing-then-passing test.
- Let the input rows be in any order.
- Add audit logging for the ring-fence at `-v 1`, `-v 2` and `-v 3`.

The original feature (commit `Testing bed and breakfast rule` and earlier) is described in [bed-and-breakfast.md](bed-and-breakfast.md). This document covers what came after.

## Legal basis checked

The statute text was read from the charteredaccountants.ie copy of the Act (irishstatutebook.ie blocks automated fetches). Revenue's worked examples PDF (Tax and Duties Manual 19-04-06a) could not be read, so no Revenue example is used as a test vector.

- **s.581(1):** a disposal of shares is identified with shares of the same class acquired in the 4 weeks before the disposal (the LIFO rule).
- **s.581(2):** the excess over those recent acquisitions is identified with shares acquired earlier.
- **s.581(3):** if a loss accrues on a disposal and shares of the same class are reacquired within 4 weeks after it, the loss is allowable only against a gain on the reacquired shares. If fewer shares are reacquired than disposed of, the allowable proportion is the proportion of the disposed shares not reacquired.
- **s.581(4):** extends the rule to spouses and civil partners living together. Not modeled, since the parser sees one account.
- **s.580:** sets FIFO for same-class shares and says it applies "subject to section 581". It contains no separate same-day rule.

## Review result

The mechanism matches s.581(3): the restricted amount is proportional to the rebought shares, attaches to the rebought lot, offsets only a gain on that lot (capped at the gain), counts as an allowable loss in the year of that gain, and is forfeited if the lot is sold without enough gain. Cost basis is left unchanged, which is the Irish approach.

Gaps found and what was done:

| # | Finding | Outcome |
|---|---|---|
| 1 | The 4-week window compared full timestamps, so a rebuy later in the day than the sale, on day 28, was missed. | Fixed (commit 1). |
| 2 | Same window problem in the s.581(1) LIFO rule: a lot bought earlier in the day than the sale, 28 days before, was sold FIFO. | Fixed (commit 2). |
| 3 | A same-day rebuy might fall under a separate same-day rule. | Withdrawn. s.580 has no such rule, so ring-fencing a same-day rebuy is correct. Documented (commit 3). |
| 4 | Rows had to be in time order. | Fixed (commit 4). |
| 5 | Loss was measured per sale, netting gain lots against loss lots. | Fixed (commit 5). |
| 6 | No audit trail for the ring-fence. | Added (commit 6). |

Open, unchanged:

- **Ticker as class:** shares of the same class are matched by ticker. A different ticker or ISIN for the same class is missed, and two classes under one ticker would be wrongly matched.
- **Pool, not pro rata:** the whole balance on a lot can offset any gain on that lot. The wording "a gain on the reacquired shares" supports it, but it is the taxpayer-favorable reading and worth confirming with an adviser.
- **Equal timestamps:** rows with identical timestamps keep their input order. A sale listed before its same-second buy fails with "not enough shares".
- **Late-period losses:** a loss in the last 4 weeks of the exported data can still be restricted by later trades.

## Changes, commit by commit

### 1. Count bed and breakfast loss window in days, not timestamps

- `startOfDay` in `pkg/trading212/bed_and_breakfast.go` truncates times to a UTC date. The pending-loss window closes when the rebuy's date is more than 28 days after the sale's date.
- Fixtures: `testdata-bed-and-breakfast-day28.csv` (sell 10 at 40 on 2024-03-01 10:00, rebuy 2024-03-29 15:00) expects the 100 loss restricted. `testdata-bed-and-breakfast-day29.csv` (rebuy 2024-03-30 09:00) expects no restriction.
- The day-28 case fails without the fix.

### 2. Count LIFO 4-week window in days, not timestamps

- The LIFO lower bound in `updateHistoryAndGetProfit` is now the start of the day 28 days before the sale.
- Fixture `testdata-lifo-day28.csv`: buy 10 at 10 on 2024-01-01, buy 10 at 20 on 2024-02-01 08:00, sell 10 at 30 on 2024-02-29 15:00. LIFO sells the second lot (profit 100). The timestamp window sold the first (profit 200).
- This changes behavior on `main` too, not only on the bed and breakfast logic.

### 3. Document day-based window and same-day rebuys

- `docs/bed-and-breakfast.md` now states the window is counted in calendar days (UTC, inclusive) and explains why a same-day rebuy is ring-fenced (s.580 is FIFO only, subject to s.581).

### 4. Sort history rows by time so input need not be ordered

- `processAllHistoryFiles` reads every file into records first, then sorts all records with a stable sort on time and processes them. This handles unordered rows within a file and files that overlap or are out of order.
- `processHistoryFile` keeps its signature, now implemented as read plus sort plus process. New helpers: `readHistoryFile`, `processRecords`.
- Tests reverse the rows of seven fixtures and require an identical year summary to the in-order run. A second test reverses both files of the across-years pair. Both fail on the old processor.
- Side effect: errors raised while processing a record no longer name the file, because records from all files are merged first. Read and parse errors still do.
- README and docs updated: the ordering requirement is gone, except for identical timestamps.

### 5. Treat each matched lot of a sale as its own disposal

- Previously a sale's lot results were summed, and only the net sign decided whether a pending loss existed and which aggregate (gain or loss) it counted in. A loss lot netted against a gain lot was never ring-fenced.
- `updateHistoryAndGetProfit` now returns a `saleResult` with the sale proceeds and a list of `lotSale` entries (shares, profit, restricted loss used). `Process` creates a pending loss for each loss lot, with that lot's shares and loss, and classifies `ProfitAggregates` and `LossAggregates` per lot.
- Fixture `testdata-bed-and-breakfast-mixed-lots.csv`: buy 10 at 50, buy 10 at 30, sell all 20 at 40 (lot results −100 and +100, net 0), rebuy 20 at 40 four days later. Expected: `Profits` 100, `ProfitAggregates` 100, `LossAggregates` 0, `RestrictedLosses` −100. The old code gave 0 for all of them.
- Behavior change to know about: `ProfitAggregates` and `LossAggregates` on `main` were already netted per sale, so they now differ for any mixed sale even without a rebuy. `Profits` is only affected when the loss lot is rebought. Direction: the old behavior could only understate restricted losses, so tax was understated, never overstated.
- Rationale: s.581(1) identifies disposed shares with specific acquisitions, which supports computing each identified lot separately. The statute does not spell out the point, so this is the better-supported reading rather than a certain one.

### 6. Log bed and breakfast ring-fencing at -v 1, 2 and 3

All messages start with `bed and breakfast:`. Levels follow the existing convention (V1 key events, V2 detail, V3 trace).

| Level | Events |
|---|---|
| `-v 1` | loss restricted to rebought shares; restricted loss offset against a gain on the rebought shares; unused restricted loss forfeited |
| `-v 2` | loss pending, with its window end date; pending loss remaining after a match; window closed, so the unmatched part stays a general loss; lot split; lot sold without a gain, restricted loss kept |
| `-v 3` | each buy checked against pending losses; buy that precedes the loss sale; buy that carries no restriction |

To trace one ticker: `go run cmd/main.go -config <config> -v 2 -allowTickers ABC123`.

### 7. This document

Added with the commit-message expansion, so per-commit reasoning is also kept in `git log`.

## Verification

- `go test ./...` passes. Each fix has a test that was shown failing without the change and passing with it (checked by stashing the production change).
- The program was run before and after each change on a private dataset. Differences were limited to the effects described under commits 4, 5 and the rounding note below, and each difference was traced to the new rule through the `-v 1` log. The data and figures are not recorded here.
- Rounding: decimal division can change the last digit of a long aggregate between runs of different code paths. Differences at the 1e-16 level are not behavior changes.

## Rollback

Each commit is independent and can be reverted alone. Commit 5 is the only one that changes numbers in ordinary (non-edge) cases and is the one to revert if the per-sale netting is preferred.
