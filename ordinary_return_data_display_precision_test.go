package vmcommon

import (
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/vm"
	"github.com/stretchr/testify/require"
)

func TestOrdinaryReturnDataDisplayPrecision(t *testing.T) {
	t.Parallel()

	// Detached display bytes for 2^64 + 5 with a leading zero, followed
	// by an unrelated display item. No VM or contract call is involved.
	value := []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 5}
	out := &VMOutput{ReturnData: [][]byte{value, []byte("trailing-display")}}
	const decimal = "18446744073709551621"
	const hexadecimal = "00010000000000000005"

	data, err := out.GetFirstReturnData(vm.AsBigInt)
	require.NoError(t, err)
	number, ok := data.(*big.Int)
	require.True(t, ok)
	require.Equal(t, decimal, number.String())

	// The returned numeric display value is independent of its input bytes.
	number.SetInt64(42)
	data, err = out.GetFirstReturnData(vm.AsBigIntString)
	require.NoError(t, err)
	require.Equal(t, decimal, data)
	data, err = out.GetFirstReturnData(vm.AsHex)
	require.NoError(t, err)
	require.Equal(t, hexadecimal, data)

	text := &VMOutput{ReturnData: [][]byte{[]byte("label-\u03b4"), []byte("another-label")}}
	data, err = text.GetFirstReturnData(vm.AsString)
	require.NoError(t, err)
	require.Equal(t, "label-\u03b4", data)
}
