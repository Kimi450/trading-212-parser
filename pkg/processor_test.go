package pkg

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"trading212-parser.kimi450.com/pkg/config"
	"trading212-parser.kimi450.com/pkg/trading212"
)

func TestProcessHistoryFileLIFO(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())

	bookkeeper := trading212.NewBookkeeper()

	// Expected-value arithmetic (from the fixture):
	// profit should be 39

	historyFile := config.HistoryFile{
		Year: 2024,
		Path: "../test-data/testdata-lifo-only.csv",
	}
	summary, err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})

	assert.NoError(t, err)
	t.Log(summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(39), summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(56), summary.SaleAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(39), summary.ProfitAggregates.Overall)

}

func TestProcessHistoryFileFIFO(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())

	bookkeeper := trading212.NewBookkeeper()

	// Expected-value arithmetic (from the fixture):
	// profit should be 42

	historyFile := config.HistoryFile{
		Year: 2024,
		Path: "../test-data/testdata-fifo-only.csv",
	}
	summary, err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})

	assert.NoError(t, err)
	t.Log(summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(42), summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(56), summary.SaleAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(42), summary.ProfitAggregates.Overall)

}

func TestProcessHistoryFileCurrency(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())

	bookkeeper := trading212.NewBookkeeper()

	// Expected-value arithmetic (from the fixture):
	// (8*2/1.25-0.1) - (8*1/1.6+0.08)
	// (2*10/2-0.3) - (2*1/1.6+0.02)
	// (2*10/2-0.3) - (2*2/2.5+0.08)

	historyFile := config.HistoryFile{
		Year: 2024,
		Path: "../test-data/testdata-currency.csv",
	}
	summary, err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})

	assert.NoError(t, err)
	assertEqualDecimals(t, decimal.NewFromFloat(24.07), summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromFloat(32.1), summary.SaleAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromFloat(24.07), summary.ProfitAggregates.Overall)

}

func TestProcessHistoryFileCurrencyOverride(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())

	bookkeeper := trading212.NewBookkeeper()

	// Expected-value arithmetic (from the fixture):
	// (8*2/1.25-0.1) - (8*1/1.25)
	// (2*10/2-0.3) - (2*1/2)
	// (2*10/2-0.3) - (2*2/2)

	historyFile := config.HistoryFile{
		Year: 2024,
		Path: "../test-data/testdata-currency-override.csv",
	}
	summary, err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})

	assert.NoError(t, err)
	assertEqualDecimals(t, decimal.NewFromFloat(22.7), summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromFloat(32.1), summary.SaleAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromFloat(22.7), summary.ProfitAggregates.Overall)

}

func TestProcessAllHistoryFiles(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())

	configData := config.Config{
		HistoryFiles: []config.HistoryFile{
			{
				Year: 2025,
				Path: "../test-data/testdata-2025.csv",
			},
			{
				Year: 2022,
				Path: "../test-data/testdata-2022.csv",
			},
			{
				Year: 2023,
				Path: "../test-data/testdata-2023.csv",
			},
		},
	}

	resultMap := map[int]decimal.Decimal{
		2022: decimal.NewFromInt(-30),
		2023: decimal.NewFromInt(70),
		2025: decimal.NewFromInt(127),
	}

	saleAggregatesResultMap := map[int]decimal.Decimal{
		2022: decimal.NewFromInt(100),
		2023: decimal.NewFromInt(128),
		2025: decimal.NewFromInt(141),
	}

	lossAggregatesResultMap := map[int]decimal.Decimal{
		2022: decimal.NewFromInt(-65),
		2023: decimal.NewFromInt(0),
		2025: decimal.NewFromInt(-4),
	}

	profitAggregatesResultMap := map[int]decimal.Decimal{
		2022: decimal.NewFromInt(35),
		2023: decimal.NewFromInt(70),
		2025: decimal.NewFromInt(131),
	}

	summary, err := processAllHistoryFiles(log, []string{}, []string{}, configData)
	assert.NoError(t, err)

	for _, historyFile := range configData.HistoryFiles {
		actualProfitValue := summary.ProfitsData[historyFile.Year].Overall
		expectedProfitValue := resultMap[historyFile.Year]

		t.Log("testing profit",
			"year", historyFile.Year,
			"expected", actualProfitValue,
			"actual", expectedProfitValue)
		assertEqualDecimals(t, expectedProfitValue, actualProfitValue)

		actualSaleAggregateValue := summary.SaleAggregatesData[historyFile.Year].Overall
		expectedSaleAggregateValue := saleAggregatesResultMap[historyFile.Year]

		t.Log("testing sale aggregate data",
			"year", historyFile.Year,
			"expected", actualSaleAggregateValue,
			"actual", expectedSaleAggregateValue)
		assertEqualDecimals(t, expectedSaleAggregateValue, actualSaleAggregateValue)

		actualLossAggregateValue := summary.LossAggregatesData[historyFile.Year].Overall
		expectedLossAggregateValue := lossAggregatesResultMap[historyFile.Year]

		t.Log("testing loss aggregate data",
			"year", historyFile.Year,
			"expected", actualLossAggregateValue,
			"actual", expectedLossAggregateValue)
		assertEqualDecimals(t, expectedLossAggregateValue, actualLossAggregateValue)

		actualProfitAggregateValue := summary.ProfitAggregatesData[historyFile.Year].Overall
		expectedProfitAggregateValue := profitAggregatesResultMap[historyFile.Year]

		t.Log("testing profit aggregate data",
			"year", historyFile.Year,
			"expected", actualProfitAggregateValue,
			"actual", expectedProfitAggregateValue)
		assertEqualDecimals(t, expectedProfitAggregateValue, actualProfitAggregateValue)
	}
}

// func TestProcessHistoryFileWashSaleEasy(t *testing.T) {
// 	log := logr.FromContextOrDiscard(context.TODO())

// 	bookkeeper := trading212.NewBookkeeper()

// 	historyFile := config.HistoryFile{
// 		Year: 2024,
// 		Path: "../test-data/testdata-wash-sale.csv",
// 	}
// 	saleAggregates, profitAggregates, lossAggregates, profits, err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})

// 	assert.NoError(t, err)
// 	t.Log(summary.Profits.Overall)

// 	assertEqualDecimals(t, decimal.NewFromInt(100), summary.Profits.Overall)
// 	assertEqualDecimals(t, decimal.NewFromInt(1540), summary.SaleAggregates.Overall)
// 	assertEqualDecimals(t, decimal.NewFromInt(-100), summary.LossAggregates.Overall)
// 	assertEqualDecimals(t, decimal.NewFromInt(-100), summary.ProfitAggregates.Overall)

// }

// makes the error message more readable
func assertEqualDecimals(t *testing.T, expected, actual decimal.Decimal) {
	assert.Equal(t, expected.InexactFloat64(), actual.InexactFloat64())
}
