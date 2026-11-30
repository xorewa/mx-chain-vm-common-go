package vmcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The ordinary public return-code vocabulary is a display mapping of static
// enum values. No VM invocation, error production or transaction occurs.
func TestQualSP218Z4Common65fOrdinaryReturnCodeDisplay(t *testing.T) {
	cases := []struct {
		code ReturnCode
		want string
	}{
		{Ok, "ok"},
		{FunctionNotFound, "function not found"},
		{FunctionWrongSignature, "wrong signature for function"},
		{ContractNotFound, "contract not found"},
		{UserError, "user error"},
		{OutOfGas, "out of gas"},
		{AccountCollision, "account collision"},
		{OutOfFunds, "out of funds"},
		{CallStackOverFlow, "call stack overflow"},
		{ContractInvalid, "contract invalid"},
		{ExecutionFailed, "execution failed"},
		{UpgradeFailed, "unknown error, code: 11"},
		{SimulateFailed, "unknown error, code: 12"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, tc.code.String())
	}
}

// Read already-formed ordinary log display fields; the selected data is
// representation-only and neither interpreted nor executed as a call.
func TestQualSP218Z4Common65fOrdinaryLogDataDisplay(t *testing.T) {
	args := [][]byte{[]byte("first label"), []byte("second label")}
	data := FormatLogDataForCall("ordinary call label", "ordinary name", args)
	require.Equal(t, [][]byte{[]byte("ordinary call label"), []byte("ordinary name"), []byte("first label"), []byte("second label")}, data)
	entry := &LogEntry{Data: data}
	require.Equal(t, []byte("ordinary call label"), entry.GetFirstDataItem())
	require.Nil(t, (&LogEntry{}).GetFirstDataItem())

	withoutArgs := FormatLogDataForCall("ordinary call label", "ordinary name", nil)
	require.Equal(t, [][]byte{[]byte("ordinary call label"), []byte("ordinary name")}, withoutArgs)
}
