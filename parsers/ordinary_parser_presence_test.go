package parsers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryParserPresenceReporting(t *testing.T) {
	t.Parallel()

	require.False(t, NewCallArgsParser().IsInterfaceNil())
	require.False(t, NewDeployArgsParser().IsInterfaceNil())
	require.False(t, NewStorageUpdatesParser().IsInterfaceNil())

	var call *callArgsParser
	var deploy *deployArgsParser
	var storage *storageUpdatesParser
	require.True(t, call.IsInterfaceNil())
	require.True(t, deploy.IsInterfaceNil())
	require.True(t, storage.IsInterfaceNil())
}
