package vmcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryReturnCodeFormatting(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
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
		{ReturnCode(99), "unknown error, code: 99"},
	} {
		require.Equal(t, tc.want, tc.code.String())
	}
}

func TestOrdinarySafeSubUint64(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		a, b, want uint64
	}{
		{9, 4, 5},
		{9, 9, 0},
		{9, 0, 9},
		{0, 0, 0},
	} {
		got, err := SafeSubUint64(tc.a, tc.b)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}

	got, err := SafeSubUint64(1, 2)
	require.ErrorIs(t, err, ErrSubtractionOverflow)
	require.Zero(t, got)
}
