package trading212

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseDecimal(t *testing.T) {
	for in, want := range map[string]string{
		"":      "0",
		"1.5":   "1.5",
		"-2.25": "-2.25",
		"1e-3":  "0.001",
	} {
		got, err := parseDecimal(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got.String(), in)
	}

	for _, bad := range []string{"abc"} {
		_, err := parseDecimal(bad)
		require.Error(t, err, bad)
	}
}

func TestNewScannerEmptyInput(t *testing.T) {
	_, err := NewScanner(strings.NewReader(""))
	require.Error(t, err)
}

func TestScannerSurfacesRowError(t *testing.T) {
	s, err := NewScanner(strings.NewReader("a,b\n1,2\n3\n"))
	require.NoError(t, err)

	require.True(t, s.Scan())
	require.False(t, s.Scan()) // ragged row
	require.Error(t, s.Err())
}

func TestScannerCleanEOF(t *testing.T) {
	s, err := NewScanner(strings.NewReader("a,b\n1,2\n"))
	require.NoError(t, err)

	require.True(t, s.Scan())
	require.False(t, s.Scan())
	require.NoError(t, s.Err())
}
