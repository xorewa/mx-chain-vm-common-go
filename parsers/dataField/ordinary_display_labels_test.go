package datafield

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryDisplayLabelMembership(t *testing.T) {
	t.Parallel()

	labels := []string{"summary", "details", "history"}
	require.True(t, isBuiltInFunction(labels, "summary"))
	require.True(t, isBuiltInFunction(labels, "history"))
	require.False(t, isBuiltInFunction(labels, "overview"))
}
