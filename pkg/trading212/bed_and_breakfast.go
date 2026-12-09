package trading212

// Bed and breakfast rule (TCA 1997 s.581(3)); see docs/bed-and-breakfast.md.

import (
	"slices"
	"time"

	"github.com/go-logr/logr"
	"github.com/shopspring/decimal"
)

const bedAndBreakfastDays = 7 * 4

// startOfDay drops the time of day: the 4 weeks of s.581 are counted in days,
// so a rebuy late on day 28 is still inside the window.
func startOfDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// pendingLoss is a loss sale whose loss can still be restricted by a rebuy.
type pendingLoss struct {
	time       time.Time
	year       int
	recordType RecordType
	shares     decimal.Decimal // sold shares not yet matched by a rebuy
	loss       decimal.Decimal // positive loss on those unmatched shares
}

// addPendingLoss records the loss on shares sold out of one buy lot.
func (q *PurchaseHistoryStruct) addPendingLoss(log logr.Logger, sell *Record, recordType RecordType, shares, loss decimal.Decimal) {
	log.V(2).Info("bed and breakfast: loss pending, restricted if rebought in window",
		"ticker", sell.Ticker,
		"lossSale", sell.Time.String(),
		"windowEnds", startOfDay(sell.Time).AddDate(0, 0, bedAndBreakfastDays).Format(time.DateOnly),
		"shares", shares.String(),
		"loss", loss.String())
	q.pendingLosses = append(q.pendingLosses, &pendingLoss{
		time:       sell.Time,
		year:       sell.GetYear(),
		recordType: recordType,
		shares:     shares,
		loss:       loss,
	})
}

// appendBuy queues a buy. Shares bought within 4 weeks after a loss sale take
// over the matching part of that loss as a restricted loss.
func (q *PurchaseHistoryStruct) appendBuy(log logr.Logger, buy *Record) {
	// records arrive in time order, so losses older than 4 weeks can no longer be matched
	q.pendingLosses = slices.DeleteFunc(q.pendingLosses, func(pl *pendingLoss) bool {
		expired := startOfDay(buy.Time).After(startOfDay(pl.time).AddDate(0, 0, bedAndBreakfastDays))
		if expired && pl.shares.IsPositive() {
			log.V(2).Info("bed and breakfast: window closed, unmatched part stays a general loss",
				"ticker", buy.Ticker,
				"lossSale", pl.time.String(),
				"unmatchedShares", pl.shares.String(),
				"generalLoss", pl.loss.String())
		}
		return !pl.shares.IsPositive() || expired
	})
	log.V(3).Info("bed and breakfast: checking buy against pending losses",
		"ticker", buy.Ticker,
		"rebuy", buy.Time.String(),
		"shares", buy.NoOfShares.String(),
		"pendingLosses", len(q.pendingLosses))

	matched, restricted := decimal.Zero, decimal.Zero
	for _, pl := range q.pendingLosses {
		unmatched := buy.NoOfShares.Sub(matched)
		if !unmatched.IsPositive() {
			break
		}
		if buy.Time.Before(pl.time) {
			log.V(3).Info("bed and breakfast: buy precedes loss sale, not a rebuy",
				"ticker", buy.Ticker,
				"lossSale", pl.time.String(),
				"buy", buy.Time.String())
			continue
		}

		shares := decimal.Min(pl.shares, unmatched)
		amount := pl.loss // take the whole remainder on a full match to avoid rounding drift
		if shares.LessThan(pl.shares) {
			amount = pl.loss.Mul(shares).Div(pl.shares)
		}
		pl.shares = pl.shares.Sub(shares)
		pl.loss = pl.loss.Sub(amount)
		matched = matched.Add(shares)
		restricted = restricted.Add(amount)
		q.restrictLoss(pl.year, pl.recordType, amount)

		log.V(1).Info("bed and breakfast: loss restricted to rebought shares",
			"ticker", buy.Ticker,
			"lossSale", pl.time.String(),
			"rebuy", buy.Time.String(),
			"shares", shares.String(),
			"restrictedLoss", amount.String())
		log.V(2).Info("bed and breakfast: pending loss after match",
			"ticker", buy.Ticker,
			"lossSale", pl.time.String(),
			"remainingShares", pl.shares.String(),
			"remainingLoss", pl.loss.String(),
			"lossYear", pl.year)
	}

	if matched.IsZero() {
		log.V(3).Info("bed and breakfast: buy carries no restricted loss",
			"ticker", buy.Ticker, "rebuy", buy.Time.String())
		q.recordQueue.Append(buy)
		return
	}

	// only the matched shares carry the restriction
	var rest *Record
	if matched.LessThan(buy.NoOfShares) {
		rest = buy.split(matched)
	}
	buy.RestrictedLoss = restricted
	q.recordQueue.Append(buy)
	if rest != nil {
		q.recordQueue.Append(rest)
		log.V(2).Info("bed and breakfast: lot split, only matched shares carry the restriction",
			"ticker", buy.Ticker,
			"rebuy", buy.Time.String(),
			"restrictedShares", buy.NoOfShares.String(),
			"restrictedLoss", restricted.String(),
			"unrestrictedShares", rest.NoOfShares.String())
	}
}

// restrictLoss moves amount (a positive loss) out of the sale year's allowable losses.
func (q *PurchaseHistoryStruct) restrictLoss(year int, recordType RecordType, amount decimal.Decimal) {
	q.profits[year] = q.profits[year].add(recordType, amount)
	q.lossAggregates[year] = q.lossAggregates[year].add(recordType, amount)
	q.restrictedLosses[year] = q.restrictedLosses[year].add(recordType, amount.Neg())
}

// split keeps the first `shares` shares in r and returns the rest as a new lot,
// dividing the conversion fee and total proportionally.
func (r *Record) split(shares decimal.Decimal) *Record {
	rest := *r
	fee := r.CurrencyConversionFee.Mul(shares).Div(r.NoOfShares)
	total := r.Total.Mul(shares).Div(r.NoOfShares)

	r.NoOfShares, r.CurrencyConversionFee, r.Total = shares, fee, total
	rest.NoOfShares = rest.NoOfShares.Sub(shares)
	rest.CurrencyConversionFee = rest.CurrencyConversionFee.Sub(fee)
	rest.Total = rest.Total.Sub(total)
	return &rest
}

// useRestrictedLoss offsets gain with the lot's restricted loss balance and
// returns the amount used. The whole balance is available to any gain on the
// lot, as the loss is tied to the rebought shares collectively.
func (r *Record) useRestrictedLoss(gain decimal.Decimal) decimal.Decimal {
	if !gain.IsPositive() || !r.RestrictedLoss.IsPositive() {
		return decimal.Zero
	}
	used := decimal.Min(gain, r.RestrictedLoss)
	r.RestrictedLoss = r.RestrictedLoss.Sub(used)
	return used
}

// logRestrictedLossUse logs how a lot's restricted loss fared against the
// result of selling shares out of it (after useRestrictedLoss ran).
func logRestrictedLossUse(log logr.Logger, lot *Record, lotProfit, used decimal.Decimal) {
	switch {
	case used.IsPositive():
		log.V(1).Info("bed and breakfast: restricted loss offset against gain on rebought shares",
			"ticker", lot.Ticker,
			"lot", lot.Time.String(),
			"gain", lotProfit.String(),
			"used", used.String(),
			"balanceLeft", lot.RestrictedLoss.String())
	case lot.RestrictedLoss.IsPositive():
		log.V(2).Info("bed and breakfast: no gain on lot, restricted loss kept",
			"ticker", lot.Ticker,
			"lot", lot.Time.String(),
			"result", lotProfit.String(),
			"balance", lot.RestrictedLoss.String())
	}
}
