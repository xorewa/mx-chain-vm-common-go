package vmcommon

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/vm"
	"github.com/stretchr/testify/require"
)

func TestOrdinaryReturnDataDisplayUsesFirstItem(t *testing.T) {
	t.Parallel()

	output := VMOutput{ReturnData: [][]byte{[]byte("first"), []byte("second")}}
	value, err := output.GetFirstReturnData(vm.AsString)
	require.NoError(t, err)
	require.Equal(t, "first", value)
}
