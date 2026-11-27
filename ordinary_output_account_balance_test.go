package vmcommon

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryOutputAccountInitialBalanceDelta(t *testing.T) {
	t.Parallel()

	account := &OutputAccount{}
	first := &OutputAccount{BalanceDelta: big.NewInt(7), GasUsed: 11}
	second := &OutputAccount{BalanceDelta: big.NewInt(5), GasUsed: 13}

	account.MergeOutputAccounts(first)
	require.Equal(t, big.NewInt(7), account.BalanceDelta)
	require.EqualValues(t, 11, account.GasUsed)

	account.MergeOutputAccounts(second)
	require.Equal(t, big.NewInt(12), account.BalanceDelta)
	require.EqualValues(t, 13, account.GasUsed)
	require.Equal(t, big.NewInt(7), first.BalanceDelta)
	require.Equal(t, big.NewInt(5), second.BalanceDelta)
}
