package trading212

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetType(t *testing.T) {
	for ticker, want := range map[string]RecordType{
		"VUSA": ETF,
		"VUAA": ETF,
		"VWCE": ETF,
		"EQAC": ETF,
		"AAPL": Stock,
	} {
		require.Equal(t, want, (&Record{Ticker: ticker}).GetType(), ticker)
	}
}
