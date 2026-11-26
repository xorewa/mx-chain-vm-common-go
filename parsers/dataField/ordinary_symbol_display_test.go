package datafield

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryPlainSymbolDisplay(t *testing.T) {
	t.Parallel()

	name, nonce := extractTokenAndNonce([]byte("EGLD"))
	require.Equal(t, "EGLD", name)
	require.Zero(t, nonce)
}
