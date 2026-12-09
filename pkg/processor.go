package pkg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"

	"github.com/ansel1/merry/v2"
	"github.com/go-logr/logr"
	"trading212-parser.kimi450.com/pkg/config"
	"trading212-parser.kimi450.com/pkg/logging"
	"trading212-parser.kimi450.com/pkg/trading212"
)

type Report struct {
	ProfitsData          map[int]trading212.StockSummary
	SaleAggregatesData   map[int]trading212.StockSummary
	LossAggregatesData   map[int]trading212.StockSummary
	ProfitAggregatesData map[int]trading212.StockSummary
	RestrictedLossesData map[int]trading212.StockSummary
}

// YearSummary holds the results for one tax year.
type YearSummary struct {
	SaleAggregates   trading212.StockSummary
	ProfitAggregates trading212.StockSummary
	LossAggregates   trading212.StockSummary
	Profits          trading212.StockSummary
	// losses from sales in this year restricted by the bed and breakfast rule
	RestrictedLosses trading212.StockSummary
}

func getLog(logBundleBaseDir string, loggingLevel int) (logr.Logger, string, error) {
	logBundleDir := path.Join(logBundleBaseDir,
		config.GetDateTimePrefixForFile()+"-log-bundle")
	if _, err := os.Stat(logBundleDir); errors.Is(err, os.ErrNotExist) {
		err := os.Mkdir(logBundleDir, os.ModePerm)
		if err != nil {
			return logr.Logger{}, "", fmt.Errorf("failed to create log bundle directory: %w", err)
		}
	}

	logFilePath := path.Join(logBundleDir,
		fmt.Sprintf("%s-script-logs.txt", config.GetDateTimePrefixForFile()))
	_, log, err := logging.GetDefaultFileAndConsoleLogger(logFilePath, false, loggingLevel)
	if err != nil {
		return logr.Logger{}, "", fmt.Errorf("failed to setup logger: %w", err)
	}
	return log, logBundleDir, nil
}

func Process(logBundleBaseDir string, loggingLevel int,
	configFilePath string, allowTickers, skipTickers []string) (Report, error) {
	var err error
	log := logr.FromContextOrDiscard(context.TODO())
	logBundleDir := ""
	if logBundleBaseDir != "" {
		log, logBundleDir, err = getLog(logBundleBaseDir, loggingLevel)
		if err != nil {
			return Report{}, err
		}
	}

	log.V(0).Info("log bundle directory", "filePath", logBundleDir)

	log.V(0).Info("running",
		"logBundleDir", logBundleDir,
		"configFilePath", configFilePath,
		"allowTickers", allowTickers,
		"skipTickers", skipTickers)

	configData, err := config.ParseConfigFile(configFilePath)
	if err != nil {
		return Report{}, merry.Errorf("failed to parse config: %w", err)
	}

	return processAllHistoryFiles(log, allowTickers, skipTickers, *configData)
}

func processAllHistoryFiles(log logr.Logger, allowTickers, skipTickers []string, configData config.Config) (Report, error) {
	summary := Report{
		ProfitsData:          make(map[int]trading212.StockSummary),
		SaleAggregatesData:   make(map[int]trading212.StockSummary),
		LossAggregatesData:   make(map[int]trading212.StockSummary),
		ProfitAggregatesData: make(map[int]trading212.StockSummary),
		RestrictedLossesData: make(map[int]trading212.StockSummary),
	}
	bookkeeper := trading212.NewBookkeeper()

	// sort files by year to ensure correct processing
	slices.SortFunc(configData.HistoryFiles, func(first, second config.HistoryFile) int {
		return cmp.Compare(first.Year, second.Year)
	})

	var records []trading212.Record
	for _, historyFile := range configData.HistoryFiles {
		log.V(0).Info("processing file", "year", historyFile.Year, "path", historyFile.Path)

		fileRecords, err := readHistoryFile(log, historyFile, allowTickers, skipTickers)
		if err != nil {
			return summary, merry.Errorf("failed to read file (year %d, path %s): %w",
				historyFile.Year, historyFile.Path, err)
		}
		records = append(records, fileRecords...)
	}

	// all files are merged before processing so rows need not be in time order,
	// within or across files
	if err := processRecords(log, bookkeeper, records); err != nil {
		return summary, err
	}

	// summarize only after all files: a rebuy early in one year can restrict
	// a loss from the end of the previous year
	for _, historyFile := range configData.HistoryFiles {
		yearSummary := summarizeYear(bookkeeper, historyFile.Year)

		log.V(0).Info("summary",
			"year", historyFile.Year,
			"profits", yearSummary.Profits,
		)

		log.V(0).Info("summary",
			"year", historyFile.Year,
			"sale aggregates", yearSummary.SaleAggregates,
		)

		log.V(0).Info("summary",
			"year", historyFile.Year,
			"loss aggregates", yearSummary.LossAggregates,
		)

		log.V(0).Info("summary",
			"year", historyFile.Year,
			"profit aggregates", yearSummary.ProfitAggregates,
		)

		log.V(0).Info("summary",
			"year", historyFile.Year,
			"restricted losses", yearSummary.RestrictedLosses,
		)

		summary.ProfitsData[historyFile.Year] = yearSummary.Profits
		summary.SaleAggregatesData[historyFile.Year] = yearSummary.SaleAggregates
		summary.LossAggregatesData[historyFile.Year] = yearSummary.LossAggregates
		summary.ProfitAggregatesData[historyFile.Year] = yearSummary.ProfitAggregates
		summary.RestrictedLossesData[historyFile.Year] = yearSummary.RestrictedLosses
	}
	return summary, nil
}

func summarizeYear(bookkeeper trading212.BookKeeper, year int) YearSummary {
	return YearSummary{
		SaleAggregates:   bookkeeper.GetSaleAggregatesForYear(year),
		ProfitAggregates: bookkeeper.GetProfitAggregatesForYear(year),
		LossAggregates:   bookkeeper.GetLossAggregatesForYear(year),
		Profits:          bookkeeper.GetProfitForYear(year),
		RestrictedLosses: bookkeeper.GetRestrictedLossesForYear(year),
	}
}

func processHistoryFile(log logr.Logger, bookkeeper trading212.BookKeeper,
	historyFile config.HistoryFile,
	allowTickers, skipTickers []string) error {

	records, err := readHistoryFile(log, historyFile, allowTickers, skipTickers)
	if err != nil {
		return err
	}
	return processRecords(log, bookkeeper, records)
}

// processRecords processes records in time order. The sort is stable, so rows
// with equal times keep their input order.
func processRecords(log logr.Logger, bookkeeper trading212.BookKeeper, records []trading212.Record) error {
	slices.SortStableFunc(records, func(a, b trading212.Record) int {
		return a.Time.Compare(b.Time)
	})
	for _, record := range records {
		if err := bookkeeper.FindOrCreateEntryAndProcess(log, record.Ticker, record); err != nil {
			return err
		}
	}
	return nil
}

// readHistoryFile returns the file's records that pass the ticker filters, in file order.
func readHistoryFile(log logr.Logger, historyFile config.HistoryFile,
	allowTickers, skipTickers []string) ([]trading212.Record, error) {

	file, err := os.Open(historyFile.Path)
	if err != nil {
		return nil, merry.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	csvReader, err := trading212.NewScanner(file)
	if err != nil {
		return nil, err
	}
	var records []trading212.Record
	for csvReader.Scan() {
		record, err := csvReader.ToRecord(log)
		if err != nil {
			return nil, merry.Errorf("failed to process file: %w", err)
		}

		if len(skipTickers) > 0 && valueInList(record.Ticker, skipTickers) {
			continue
		}
		if len(allowTickers) == 0 || valueInList(record.Ticker, allowTickers) {
			records = append(records, record)
		}
	}
	if err := csvReader.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func valueInList(value string, list []string) bool {
	for _, i := range list {
		if value == i {
			return true
		}
	}
	return false
}
