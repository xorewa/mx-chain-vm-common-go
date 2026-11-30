package vmcommon

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

// Merge only already-created in-memory output labels. No deployed code,
// transaction, account state, storage backend, or call is involved.
func TestQualSP218Z4Common65fOrdinaryOutputMetadata(t *testing.T) {
	left := &OutputAccount{Address: []byte("ordinary record"), Nonce: 4}
	right := &OutputAccount{
		CodeMetadata:        []byte("ordinary metadata"),
		CodeDeployerAddress: []byte("ordinary producer label"),
		GasUsed:             7,
	}
	left.MergeOutputAccounts(right)
	require.Equal(t, []byte("ordinary record"), left.Address)
	require.Equal(t, uint64(4), left.Nonce)
	require.Equal(t, big.NewInt(0), left.BalanceDelta)
	require.Equal(t, []byte("ordinary metadata"), left.CodeMetadata)
	require.Equal(t, []byte("ordinary producer label"), left.CodeDeployerAddress)
	require.Equal(t, uint64(7), left.GasUsed)
	require.Empty(t, left.OutputTransfers)
}
