package vmcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryLogDataFormatting(t *testing.T) {
	t.Parallel()

	args := [][]byte{[]byte("first"), []byte("second")}
	data := FormatLogDataForCall("display", "sample", args)
	require.Equal(t, [][]byte{[]byte("display"), []byte("sample"), []byte("first"), []byte("second")}, data)
	require.Equal(t, [][]byte{[]byte("display"), []byte("sample")}, FormatLogDataForCall("display", "sample", nil))

	entry := LogEntry{Data: data}
	require.Equal(t, []byte("display"), entry.GetFirstDataItem())
	require.Nil(t, (&LogEntry{}).GetFirstDataItem())
}
