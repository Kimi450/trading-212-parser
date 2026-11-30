package trading212

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoveItemRemovesOnlyThatPointer(t *testing.T) {
	q := NewRecordQueue()
	// identical by value, distinct lots
	first, second := &Record{Ticker: "X"}, &Record{Ticker: "X"}
	q.Append(first)
	q.Append(second)

	q.RemoveItem(first)

	require.Equal(t, 1, q.Size())
	require.Same(t, second, q.Peek(0))
}
