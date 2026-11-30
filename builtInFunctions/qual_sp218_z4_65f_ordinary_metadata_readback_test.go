package builtInFunctions

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	"github.com/multiversx/mx-chain-vm-common-go/mock"
	"github.com/stretchr/testify/require"
)

// Ordinary in-memory metadata reconciliation for existing complete version
// records. No token transfer, contract call, account or storage access occurs.
func TestQualSP218Z4Common65fOrdinaryMetadataReadback(t *testing.T) {
	m := &mock.MarshalizerMock{}
	currentVersion := &esdt.MetaDataVersion{Name: 4, Hash: 4, URIs: 4}
	incomingVersion := &esdt.MetaDataVersion{Name: 2, Hash: 2, URIs: 2}
	currentBytes, err := m.Marshal(currentVersion)
	require.NoError(t, err)
	incomingBytes, err := m.Marshal(incomingVersion)
	require.NoError(t, err)

	current := &esdt.ESDigitalToken{
		Reserved: currentBytes,
		TokenMetaData: &esdt.MetaData{
			Name: []byte("current label"), Hash: []byte("current digest label"), URIs: [][]byte{[]byte("current location label")},
		},
	}
	incoming := &esdt.ESDigitalToken{
		Reserved: incomingBytes,
		TokenMetaData: &esdt.MetaData{
			Name: []byte("earlier label"), Hash: []byte("earlier digest label"), URIs: [][]byte{[]byte("earlier location label")},
		},
	}
	flags := &mock.EnableEpochsHandlerStub{IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
		return flag == DynamicEsdtFlag
	}}
	result, err := getLatestMetaData(current, incoming, flags, m)
	require.NoError(t, err)
	require.Equal(t, []byte("current label"), result.TokenMetaData.Name)
	require.Equal(t, []byte("current digest label"), result.TokenMetaData.Hash)
	require.Equal(t, [][]byte{[]byte("current location label")}, result.TokenMetaData.URIs)
	var version esdt.MetaDataVersion
	require.NoError(t, m.Unmarshal(&version, result.Reserved))
	require.Equal(t, *currentVersion, version)
}
