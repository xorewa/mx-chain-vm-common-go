package datafield

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryIdentifierDisplayWithoutNonce(t *testing.T) {
	t.Parallel()

	const token = "SAMPLE-abcdef"
	require.Empty(t, computeTokenIdentifier(token, 0))

	name, nonce := extractTokenAndNonce([]byte(token))
	require.Equal(t, token, name)
	require.Zero(t, nonce)
}
