package trading212

// https://stackoverflow.com/questions/24999079/reading-csv-file-in-go

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/shopspring/decimal"

	"github.com/ansel1/merry/v2"
)

type Scanner struct {
	Reader *csv.Reader
	Head   []string
	Row    []string
	err    error
}

func NewScanner(o io.Reader) (Scanner, error) {
	csv_o := csv.NewReader(o)
	header, err := csv_o.Read()
	if err != nil {
		return Scanner{}, merry.Errorf("failed to read csv header: %w", err)
	}
	return Scanner{Reader: csv_o, Head: header}, nil
}

// Scan advances to the next row. It returns false at the end of the input or on
// a read error; callers must check Err() afterwards to tell them apart.
func (o *Scanner) Scan() bool {
	row, err := o.Reader.Read()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			o.err = merry.Errorf("failed to read csv row: %w", err)
		}
		return false
	}
	o.Row = row
	return true
}

// Err returns the first non-EOF error encountered by Scan.
func (o *Scanner) Err() error {
	return o.err
}

func (o *Scanner) toJson() string {
	json := ""
	for i, value := range o.Row {
		value = strings.TrimSpace(value)
		if i != 0 {
			json += ",\n"
		}
		json += "\"" + o.Head[i] + "\":\"" + value + "\""
	}
	json = "{\n" + json + "\n}"
	return json
}

func (o *Scanner) ToRecord(log logr.Logger) (Record, error) {
	record := Record{}

	jsonString := []byte(o.toJson())
	recordDto := RecordDTO{}
	err := json.Unmarshal(jsonString, &recordDto)
	if err != nil {
		return record, merry.Errorf("failed to unmarshall json to record: %w", err)
	}

	// cannot find a cleaner and simpler way to do this
	record.Action = recordDto.Action
	recordDto.Time = strings.Replace(recordDto.Time, "\xc2\xa0", " ", -1)
	parsedTime, err := time.Parse("2006-01-02 15:04:05+00:00", recordDto.Time)
	if err != nil {
		return record, merry.Errorf("failed to parse time: %w", err)
	}
	record.Time = parsedTime
	record.Isin = recordDto.Isin
	record.Ticker = recordDto.Ticker
	record.Name = recordDto.Name
	record.CurrencyPriceShare = recordDto.CurrencyPriceShare
	record.CurrencyResult = recordDto.CurrencyResult
	record.CurrencyTotal = recordDto.CurrencyTotal
	record.CurrencyWithholdingTax = recordDto.CurrencyWithholdingTax
	record.CurrencyStampDutyReserveTax = recordDto.CurrencyStampDutyReserveTax
	record.Notes = recordDto.Notes
	record.ID = recordDto.ID
	record.CurrencyCurrencyConversionFee = recordDto.CurrencyCurrencyConversionFee

	record.NoOfShares, err = parseDecimal(recordDto.NoOfShares)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'NoOfShares': %w", err)
	}
	record.PriceShare, err = parseDecimal(recordDto.PriceShare)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'PriceShare': %w", err)
	}
	record.ExchangeRate, err = parseDecimal(recordDto.ExchangeRate)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'ExchangeRate': %w", err)
	}
	record.Result, err = parseDecimal(recordDto.Result)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'Result': %w", err)
	}
	record.Total, err = parseDecimal(recordDto.Total)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'Total': %w", err)
	}
	record.WithholdingTax, err = parseDecimal(recordDto.WithholdingTax)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'WithholdingTax': %w", err)
	}
	record.StampDutyReserveTax, err = parseDecimal(recordDto.StampDutyReserveTax)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'StampDutyReserveTax': %w", err)
	}
	record.CurrencyConversionFee, err = parseDecimal(recordDto.CurrencyConversionFee)
	if err != nil {
		return record, merry.Errorf("failed to parse float for record DTO 'CurrencyConversionFee': %w", err)
	}
	err = record.AdjustForSplit()
	if err != nil {
		return record, merry.Errorf("failed to adjust for split: %w", err)
	}

	return record, nil
}

// parseDecimal treats empty and "Not available" (Trading 212 uses it for the
// exchange rate on dividend rows) as zero; anything else must be a valid decimal.
func parseDecimal(value string) (decimal.Decimal, error) {
	if value == "" || value == "Not available" {
		return decimal.Zero, nil
	}
	out, err := decimal.NewFromString(value)
	if err != nil {
		return decimal.Zero, merry.Errorf("failed to parse decimal %q: %w", value, err)
	}
	return out, nil
}
