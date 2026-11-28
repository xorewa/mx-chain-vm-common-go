package datafield

import (
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/stretchr/testify/require"
)

func TestOrdinaryInstanceLabelDisplayDTO(t *testing.T) {
	t.Parallel()

	// Project a local instance label into a response DTO, without dispatch.
	const displayLabel = "ordinaryInstanceDisplay"
	instanceLabel := append([]byte("LABEL-abcdef"), byte(7))
	result := parseBlockingOperationESDT([][]byte{instanceLabel}, displayLabel)
	require.Equal(t, &ResponseParseData{
		Operation: displayLabel,
		Tokens:    []string{"LABEL-abcdef-07"},
	}, result)
}

func TestOrdinaryCreatorLabelDisplayDTO(t *testing.T) {
	t.Parallel()

	// The metadata enum is used solely as a response label in this pure DTO helper.
	args := [][]byte{[]byte("LABEL-abcdef"), {7}}
	result := parseModifyOperationNFT(args, core.ESDTModifyCreator)
	require.Equal(t, &ResponseParseData{
		Operation: core.ESDTModifyCreator,
		Tokens:    []string{"LABEL-abcdef-07"},
	}, result)
}
