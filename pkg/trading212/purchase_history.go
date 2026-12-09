package trading212

import (
	"fmt"
	"strings"
	"time"

	"github.com/ansel1/merry/v2"
	"github.com/go-logr/logr"
	"github.com/shopspring/decimal"
)

type PurchaseHistory interface {
	GetRecordQueue() RecordQueue
	Process(log logr.Logger, newRecord *Record) error
	GetProfitForYear(year int) StockSummary
	GetSaleAggregatesForYear(year int) StockSummary
	GetLossAggregatesForYear(year int) StockSummary
	GetProfitAggregatesForYear(year int) StockSummary
	GetRestrictedLossesForYear(year int) StockSummary
}

type PurchaseHistoryStruct struct {
	recordQueue      RecordQueue
	profits          map[int]StockSummary
	saleAggregates   map[int]StockSummary
	lossAggregates   map[int]StockSummary
	profitAggregates map[int]StockSummary
	restrictedLosses map[int]StockSummary
	pendingLosses    []*pendingLoss
}

func NewPurchaseHistory(recordQueue RecordQueue) PurchaseHistory {
	return &PurchaseHistoryStruct{
		recordQueue:      recordQueue,
		profits:          make(map[int]StockSummary),
		saleAggregates:   make(map[int]StockSummary),
		lossAggregates:   make(map[int]StockSummary),
		profitAggregates: make(map[int]StockSummary),
		restrictedLosses: make(map[int]StockSummary),
	}
}

func (q *PurchaseHistoryStruct) GetRecordQueue() RecordQueue {
	return q.recordQueue
}

func (q *PurchaseHistoryStruct) GetProfitForYear(year int) StockSummary {
	return q.profits[year]
}

func (q *PurchaseHistoryStruct) GetSaleAggregatesForYear(year int) StockSummary {
	return q.saleAggregates[year]
}

func (q *PurchaseHistoryStruct) GetLossAggregatesForYear(year int) StockSummary {
	return q.lossAggregates[year]
}

func (q *PurchaseHistoryStruct) GetProfitAggregatesForYear(year int) StockSummary {
	return q.profitAggregates[year]
}

func (q *PurchaseHistoryStruct) GetRestrictedLossesForYear(year int) StockSummary {
	return q.restrictedLosses[year]
}

func (q *PurchaseHistoryStruct) Process(log logr.Logger, newRecord *Record) error {
	if !strings.Contains(newRecord.Action, "buy") && !strings.Contains(newRecord.Action, "sell") {
		return nil
	}

	log.V(1).Info(fmt.Sprintf("%-12s", newRecord.Action),
		"ticker", fmt.Sprintf("%-5s", newRecord.Ticker),
		"date", newRecord.Time.String(),
		"PriceShare", fmt.Sprintf("%7s", newRecord.PriceShare.StringFixed(2)),
		"NoOfShares", fmt.Sprintf("%6s", newRecord.NoOfShares.StringFixed(2)),
		"splitadjusted", fmt.Sprintf("%-5t", newRecord.SplitAdjusted.Done),
	)
	recordType := newRecord.GetType()
	if recordType != Stock && recordType != ETF {
		return merry.Errorf("invalid record type: %s", recordType)
	}

	if strings.Contains(newRecord.Action, "buy") {
		q.appendBuy(log, newRecord)
		return nil
	}

	year := newRecord.GetYear()
	sellPrice, profit, usedRestrictedLoss, err := q.updateHistoryAndGetProfit(log, *newRecord)
	if err != nil {
		return merry.Errorf("failed to process new record: %w", err)
	}

	q.profits[year] = q.profits[year].add(recordType, profit.Sub(usedRestrictedLoss))
	q.saleAggregates[year] = q.saleAggregates[year].add(recordType, sellPrice)
	if profit.IsNegative() {
		q.lossAggregates[year] = q.lossAggregates[year].add(recordType, profit)
		q.addPendingLoss(newRecord, recordType, profit.Neg())
	} else {
		q.profitAggregates[year] = q.profitAggregates[year].add(recordType, profit)
	}
	// restricted losses used against this gain are allowable losses of this year
	if usedRestrictedLoss.IsPositive() {
		q.lossAggregates[year] = q.lossAggregates[year].add(recordType, usedRestrictedLoss.Neg())
	}

	return nil
}

func TimeIsBetween(t, min, max time.Time) bool {
	if min.After(max) {
		min, max = max, min
	}
	return (t.Equal(min) || t.After(min)) && (t.Equal(max) || t.Before(max))
}

// FIFO default
// If sold withing 4 weeks of purchase, LIFO will apply when needed
// If bought within 4 weeks of sale, if a loss occurs on the initial disposal,
// then this loss can only be offset against a gain on the sale of shares of
// the same class which were purchased within 4 weeks of that sale.
func (q *PurchaseHistoryStruct) updateHistoryAndGetProfit(
	log logr.Logger, sellRecord Record) (decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	var buyPrice, sellPrice, profit, totalSale, usedRestrictedLoss decimal.Decimal
	var err error

	for !sellRecord.NoOfShares.Equal(decimal.NewFromInt(0)) {
		if q.recordQueue.Size() <= 0 {
			return sellPrice, profit, usedRestrictedLoss, merry.Errorf("not enough shares available to sell: %s", sellRecord.Ticker)
		}

		buyRecord := q.recordQueue.Peek(0)
		lastRecord := q.recordQueue.Peek(q.recordQueue.Size() - 1)
		if TimeIsBetween(lastRecord.Time, startOfDay(sellRecord.Time).AddDate(0, 0, -bedAndBreakfastDays), sellRecord.Time) {
			// Fits the bill for LIFO
			buyRecord = lastRecord
			log.V(2).Info("LIFO processing...",
				"buyRecord", buyRecord,
				"sellRecord", sellRecord)
		}

		buyExchangeRateOverride := &buyRecord.ExchangeRate
		if sellRecord.CurrencyTotal != buyRecord.CurrencyTotal &&
			buyRecord.ExchangeRate.Equal(decimal.NewFromInt(1)) {
			// this means that conversion was taken place after purchase and selling were done
			// in the same currency as the buy. So we use the sell exchange rate to
			// culculate the buy price too to have like-for-like calculations

			buyExchangeRateOverride = &sellRecord.ExchangeRate
			log.V(2).Info("currency override",
				"old", buyRecord.ExchangeRate,
				"new", buyExchangeRateOverride)
		}

		if sellRecord.NoOfShares.LessThan(buyRecord.NoOfShares) {
			// more shares available than to sell

			logBuyRecordShareCount := buyRecord.NoOfShares
			buyPrice, err = buyRecord.GetActualPriceForQuantity(
				sellRecord.NoOfShares, buyExchangeRateOverride, true)
			if err != nil {
				return sellPrice, profit, usedRestrictedLoss, merry.Errorf("failed to get buy price for sell action: %w", err)
			}

			logSellRecordShareCount := sellRecord.NoOfShares
			// get price of sale action
			sellPrice, err = sellRecord.GetActualPriceForQuantity(
				sellRecord.NoOfShares, nil, false)
			if err != nil {
				return sellPrice, profit, usedRestrictedLoss, merry.Errorf("failed to get sell price for sell action: %w", err)
			}

			log.V(3).Info("sold buy record partially",
				"initialBuy", logBuyRecordShareCount.String(),
				"sold", logSellRecordShareCount.String(),
				"leftBuy", buyRecord.NoOfShares.String(),
				"calculated buy record price", buyPrice.String(),
				"calculated sell record price", sellPrice.String())

			sellRecord.NoOfShares = decimal.NewFromInt(0)

		} else {
			// get the profit from the sale for the number of shares you bought above
			logSellRecordShareCount := sellRecord.NoOfShares
			sellPrice, err = sellRecord.GetActualPriceForQuantity(
				buyRecord.NoOfShares, nil, false)
			if err != nil {
				return sellPrice, profit, usedRestrictedLoss, merry.Errorf("failed to get price for sell action: %w", err)
			}

			// sell off all stocks in this "buy record" to get the "buy price" at market value
			logBuyRecordShareCount := buyRecord.NoOfShares
			buyPrice, err = buyRecord.GetActualPriceForQuantity(
				buyRecord.NoOfShares, buyExchangeRateOverride, true)
			if err != nil {
				return sellPrice, profit, usedRestrictedLoss, merry.Errorf("failed to get price for sell action: %w", err)
			}

			log.V(3).Info("sold buy record fully",
				"initialToSell", logSellRecordShareCount.String(),
				"sold", logBuyRecordShareCount.String(),
				"leftToSell", sellRecord.NoOfShares.String(),
				"calculated buy record price", buyPrice.String(),
				"calculated sell record price", sellPrice.String())
		}
		totalSale = totalSale.Add(sellPrice)
		profit = profit.Add(sellPrice.Sub(buyPrice))
		usedRestrictedLoss = usedRestrictedLoss.Add(buyRecord.useRestrictedLoss(sellPrice.Sub(buyPrice)))

		log.V(2).Info("interim data",
			"sale", totalSale.String(),
			"interimProfit", sellPrice.Sub(buyPrice),
			"transactionCumulativeProfit", profit.String())

		if buyRecord.NoOfShares.LessThanOrEqual(decimal.NewFromInt(0)) {
			// get rid of record if it has no shares in it
			if buyRecord.RestrictedLoss.IsPositive() {
				log.V(1).Info("bed and breakfast: unused restricted loss forfeited",
					"ticker", buyRecord.Ticker,
					"lot", buyRecord.Time.String(),
					"forfeited", buyRecord.RestrictedLoss.String())
			}
			q.recordQueue.RemoveItem(buyRecord)
			log.V(2).Info("cleaning up empty buy record")
		}
	}

	log.V(1).Info("transaction result data",
		"sale", totalSale.String(),
		"profit", profit.String(),
		"usedRestrictedLoss", usedRestrictedLoss.String())
	return totalSale, profit, usedRestrictedLoss, nil
}
