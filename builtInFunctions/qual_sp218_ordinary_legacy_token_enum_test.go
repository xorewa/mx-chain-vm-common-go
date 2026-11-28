package builtInFunctions

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/stretchr/testify/require"
)

// Ordinary historical NFT metadata preserves its distinct legacy family in
// both directions of the detached token-family enum representation.
func TestQualSP218OrdinaryLegacyTokenFamilyEnum(t *testing.T) {
	settingsType, err := convertToGlobalSettingsHandlerTokenType(uint32(core.NonFungible))
	require.NoError(t, err)
	require.Equal(t, uint32(nonFungible), settingsType)

	tokenType, err := convertToESDTTokenType(uint32(nonFungible))
	require.NoError(t, err)
	require.Equal(t, uint32(core.NonFungible), tokenType)
}
