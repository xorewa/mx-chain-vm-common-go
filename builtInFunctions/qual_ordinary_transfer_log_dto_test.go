package builtInFunctions

import (
	"math/big"
	"testing"

	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/stretchr/testify/require"
)

// This fixture exercises only detached event DTO formatting, not token execution.
func TestQualOrdinaryTransferLogDTO(t *testing.T) {
	input := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr: []byte("display-caller"),
			Arguments:  [][]byte{[]byte("first-label"), []byte("second-label")},
		},
		Function: "display-function",
	}
	entries := []*TopicTokenData{
		{TokenID: []byte("display-token-a"), Nonce: 3, Value: big.NewInt(9)},
		{TokenID: []byte("display-token-b"), Nonce: 257, Value: big.NewInt(256)},
	}
	want := &vmcommon.LogEntry{
		Identifier: []byte("display-event"),
		Address:    []byte("display-caller"),
		Topics: [][]byte{
			[]byte("display-token-a"), {3}, {9},
			[]byte("display-token-b"), {1, 1}, {1, 0},
			[]byte("display-destination"),
		},
		Data: [][]byte{[]byte(""), []byte("display-function"), []byte("first-label"), []byte("second-label")},
	}

	t.Run("initializes local log list", func(t *testing.T) {
		out := &vmcommon.VMOutput{}
		addESDTEntryForTransferInVMOutput(input, out, []byte("display-event"), []byte("display-destination"), entries)
		require.Equal(t, []*vmcommon.LogEntry{want}, out.Logs)
	})

	t.Run("appends without altering existing log", func(t *testing.T) {
		existing := &vmcommon.LogEntry{Identifier: []byte("prior-display")}
		out := &vmcommon.VMOutput{Logs: []*vmcommon.LogEntry{existing}}
		addESDTEntryForTransferInVMOutput(input, out, []byte("display-event"), []byte("display-destination"), entries)
		require.Equal(t, []*vmcommon.LogEntry{existing, want}, out.Logs)
		require.Same(t, existing, out.Logs[0])
	})
}
