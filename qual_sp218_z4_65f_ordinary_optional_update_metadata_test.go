package vmcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Static output record representation only. An absent optional record and
// an empty record remain distinguishable; nothing is applied to storage.
func TestQualSP218Z4Common65fOrdinaryOptionalUpdateMetadata(t *testing.T) {
	original := &StorageUpdate{Offset: []byte("label"), Data: []byte("display value")}
	left := &OutputAccount{StorageUpdates: map[string]*StorageUpdate{"existing": original}}
	left.MergeStorageUpdates(nil)
	require.Len(t, left.StorageUpdates, 1)
	require.Same(t, original, left.StorageUpdates["existing"])

	empty := &StorageUpdate{}
	right := &OutputAccount{StorageUpdates: map[string]*StorageUpdate{"absent": nil, "empty": empty}}
	left.MergeStorageUpdates(right)
	require.Len(t, left.StorageUpdates, 3)
	require.Same(t, original, left.StorageUpdates["existing"])
	require.Contains(t, left.StorageUpdates, "absent")
	require.Nil(t, left.StorageUpdates["absent"])
	require.Equal(t, &StorageUpdate{}, left.StorageUpdates["empty"])
	require.NotSame(t, empty, left.StorageUpdates["empty"])
}
