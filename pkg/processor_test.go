package pkg

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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
	err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
	summary := summarizeYear(bookkeeper, historyFile.Year)

	assert.NoError(t, err)
	t.Log(summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(39), summary.Profits.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(56), summary.SaleAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregates.Overall)
	assertEqualDecimals(t, decimal.NewFromInt(39), summary.ProfitAggregates.Overall)

}

// 4 weeks are counted in days: a lot bought early on day 28 before the sale is still LIFO
func TestProcessHistoryFileLIFODay28(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())
	bookkeeper := trading212.NewBookkeeper()
	historyFile := config.HistoryFile{Year: 2024, Path: "../test-data/testdata-lifo-day28.csv"}

	err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
	summary := summarizeYear(bookkeeper, historyFile.Year)

	assert.NoError(t, err)
	// LIFO sells the 20-per-share lot: 300 - 200
	assertEqualDecimals(t, decimal.NewFromInt(100), summary.Profits.Overall)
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
	err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
	summary := summarizeYear(bookkeeper, historyFile.Year)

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
	err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
	summary := summarizeYear(bookkeeper, historyFile.Year)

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
	err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
	summary := summarizeYear(bookkeeper, historyFile.Year)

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

// Expected values are worked through in docs/bed-and-breakfast.md.
func TestProcessHistoryFileBedAndBreakfast(t *testing.T) {
	tests := []struct {
		name                                                   string
		path                                                   string
		profits, sales, profitAggs, lossAggs, restrictedLosses float64
	}{
		// loss of 100 restricted to the 10 rebought shares; it offsets their
		// later gain of 90, the other 10 are forfeited
		{"full rebuy", "../test-data/testdata-wash-sale.csv", 100, 1540, 190, -90, -100},
		// second loss sale disposes of rebought shares, its own loss is then
		// restricted to 5 of the next 10 rebought shares (lot split)
		{"chained rebuys", "../test-data/testdata-wash-sale-complex.csv", 75, 1500, 175, -100, -125},
		// sell 100 and rebuy 40: 40% of the loss is restricted, 60% stays general
		{"partial rebuy", "../test-data/testdata-bed-and-breakfast-partial.csv", -80, 1280, 120, -200, -80},
		// window is counted in days: a rebuy late on day 28 is restricted, day 29 is not
		{"rebuy late on day 28", "../test-data/testdata-bed-and-breakfast-day28.csv", 0, 940, 90, -90, -100},
		{"rebuy on day 29", "../test-data/testdata-bed-and-breakfast-day29.csv", -10, 940, 90, -100, 0},
		// one sale hits a gain lot (+100) and a loss lot (-100); the loss lot is
		// restricted by the rebuy even though the sale nets to 0
		{"mixed lots in one sale", "../test-data/testdata-bed-and-breakfast-mixed-lots.csv", 100, 800, 100, 0, -100},
		// rebuys smaller than the sale, rebought shares sold again (LIFO and FIFO),
		// overlapping pending losses, a closed window and lot splits
		{"multi round", "../test-data/testdata-bed-and-breakfast-multi-round.csv", 41, 2688, 241, -200, -252},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := logr.FromContextOrDiscard(context.TODO())
			bookkeeper := trading212.NewBookkeeper()
			historyFile := config.HistoryFile{Year: 2024, Path: tt.path}

			err := processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{})
			summary := summarizeYear(bookkeeper, historyFile.Year)

			assert.NoError(t, err)
			assertEqualDecimals(t, decimal.NewFromFloat(tt.profits), summary.Profits.Overall)
			assertEqualDecimals(t, decimal.NewFromFloat(tt.sales), summary.SaleAggregates.Overall)
			assertEqualDecimals(t, decimal.NewFromFloat(tt.profitAggs), summary.ProfitAggregates.Overall)
			assertEqualDecimals(t, decimal.NewFromFloat(tt.lossAggs), summary.LossAggregates.Overall)
			assertEqualDecimals(t, decimal.NewFromFloat(tt.restrictedLosses), summary.RestrictedLosses.Overall)
		})
	}
}

// A December loss is restricted by a January rebuy, so the earlier year's
// figures must only be reported once the later file is processed.
func TestProcessAllHistoryFilesBedAndBreakfastAcrossYears(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())
	configData := config.Config{
		HistoryFiles: []config.HistoryFile{
			{Year: 2025, Path: "../test-data/testdata-bed-and-breakfast-2025.csv"},
			{Year: 2024, Path: "../test-data/testdata-bed-and-breakfast-2024.csv"},
		},
	}

	summary, err := processAllHistoryFiles(log, []string{}, []string{}, configData)
	assert.NoError(t, err)

	assertEqualDecimals(t, decimal.NewFromInt(0), summary.ProfitsData[2024].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(400), summary.SaleAggregatesData[2024].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.LossAggregatesData[2024].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(-100), summary.RestrictedLossesData[2024].Overall)

	// gain of 150 on the rebought shares, reduced by the restricted 100
	assertEqualDecimals(t, decimal.NewFromInt(50), summary.ProfitsData[2025].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(600), summary.SaleAggregatesData[2025].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(150), summary.ProfitAggregatesData[2025].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(-100), summary.LossAggregatesData[2025].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(0), summary.RestrictedLossesData[2025].Overall)
}

// writes a copy of the csv with its data rows in reverse order
func reversedCopy(t *testing.T, path string) string {
	data, err := os.ReadFile(path)
	assert.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	out := []string{lines[0]}
	for i := len(lines) - 1; i > 0; i-- {
		out = append(out, lines[i])
	}
	reversed := filepath.Join(t.TempDir(), filepath.Base(path))
	assert.NoError(t, os.WriteFile(reversed, []byte(strings.Join(out, "\n")+"\n"), 0o600))
	return reversed
}

// rows in reverse time order must give the same results as chronological rows
func TestProcessHistoryFileUnorderedRows(t *testing.T) {
	paths := []string{
		"../test-data/testdata-lifo-only.csv",
		"../test-data/testdata-fifo-only.csv",
		"../test-data/testdata-wash-sale.csv",
		"../test-data/testdata-wash-sale-complex.csv",
		"../test-data/testdata-bed-and-breakfast-partial.csv",
		"../test-data/testdata-bed-and-breakfast-day28.csv",
		"../test-data/testdata-lifo-day28.csv",
		"../test-data/testdata-bed-and-breakfast-multi-round.csv",
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			log := logr.FromContextOrDiscard(context.TODO())
			summaries := make([]YearSummary, 2)
			for i, p := range []string{path, reversedCopy(t, path)} {
				bookkeeper := trading212.NewBookkeeper()
				historyFile := config.HistoryFile{Year: 2024, Path: p}
				assert.NoError(t, processHistoryFile(log, bookkeeper, historyFile, []string{}, []string{}))
				summaries[i] = summarizeYear(bookkeeper, historyFile.Year)
			}
			assert.Equal(t, summaries[0], summaries[1])
		})
	}
}

// a loss in one file restricted by a rebuy in the next, with both files reversed
func TestProcessAllHistoryFilesUnorderedRows(t *testing.T) {
	log := logr.FromContextOrDiscard(context.TODO())
	configData := config.Config{
		HistoryFiles: []config.HistoryFile{
			{Year: 2024, Path: reversedCopy(t, "../test-data/testdata-bed-and-breakfast-2024.csv")},
			{Year: 2025, Path: reversedCopy(t, "../test-data/testdata-bed-and-breakfast-2025.csv")},
		},
	}

	summary, err := processAllHistoryFiles(log, []string{}, []string{}, configData)
	assert.NoError(t, err)
	assertEqualDecimals(t, decimal.NewFromInt(-100), summary.RestrictedLossesData[2024].Overall)
	assertEqualDecimals(t, decimal.NewFromInt(50), summary.ProfitsData[2025].Overall)
}

// makes the error message more readable
func assertEqualDecimals(t *testing.T, expected, actual decimal.Decimal) {
	assert.Equal(t, expected.InexactFloat64(), actual.InexactFloat64())
}
