package builtInFunctions

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var errInvalidESDTTransferGate = errors.New("invalid ESDT transfer gate or account resolver")

// esdtTransferAdmission is operation-local and never retained on a builtin.
// The native caller owns all account/dependency bindings and rollback.
type esdtTransferAdmission struct {
	function string
	gate     vmcommon.ESDTTransferGate
	parsed   *vmcommon.ParsedESDTTransfers
}

func (a *esdtTransferAdmission) check(input *vmcommon.ContractCallInput, destination []byte, minimum int, transfers []*vmcommon.ESDTTransfer, source []byte) error {
	result := &vmcommon.ParsedESDTTransfers{RcvAddr: destination, ESDTTransfers: transfers}
	if len(input.Arguments) > minimum {
		result.CallFunction = string(input.Arguments[minimum])
		result.CallArgs = input.Arguments[minimum+1:]
	}
	if err := a.gate.CheckTransfer(a.function, bytes.Clone(source), cloneParsedESDTTransfers(result), cloneESDTTransferInput(input)); err != nil {
		return err
	}
	a.parsed = cloneParsedESDTTransfers(result)
	return nil
}

// transferIdentifiers extracts only the native identifier slots for registry
// classification, never a second effect parse. Incomplete structural prefixes
// go through the old validation/error path, which rejects before a token effect.
func transferIdentifiers(function string, input *vmcommon.ContractCallInput) [][]byte {
	if input == nil {
		return nil
	}
	args := input.Arguments
	if function != core.BuiltInFunctionMultiESDTNFTTransfer {
		if len(args) == 0 {
			return nil
		}
		return [][]byte{bytes.Clone(args[0])}
	}
	countIndex, start := 0, 1
	if bytes.Equal(input.CallerAddr, input.RecipientAddr) {
		countIndex, start = 1, 2
	}
	if len(args) <= countIndex {
		return nil
	}
	count := new(big.Int).SetBytes(args[countIndex])
	// Bound inspection by actual argument bytes, before conversion/allocation.
	if !count.IsUint64() || count.Uint64() > uint64((len(args)-start)/3) {
		return nil
	}
	ids := make([][]byte, int(count.Uint64()))
	for i := range ids {
		ids[i] = bytes.Clone(args[start+i*3])
	}
	return ids
}

func executeWithESDTTransferGate(function string, input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate,
	execute func(vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, *vmcommon.ContractCallInput, *esdtTransferAdmission) (*vmcommon.VMOutput, error),
) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	if resolve == nil || check.IfNil(gate) {
		return nil, nil, errInvalidESDTTransferGate
	}
	regulated, err := gate.Classify(function, transferIdentifiers(function, input))
	if err != nil {
		return nil, nil, err
	}
	working := input
	var admission *esdtTransferAdmission
	if regulated {
		working = cloneESDTTransferInput(input)
		admission = &esdtTransferAdmission{function: function, gate: gate}
	}
	sender, receiver, err := resolve(cloneESDTTransferInput(working), regulated)
	if err != nil {
		return nil, nil, err
	}
	output, err := execute(sender, receiver, working, admission)
	if admission == nil {
		return output, nil, err
	}
	return output, cloneParsedESDTTransfers(admission.parsed), err
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes this builtin's native parse.
func (e *esdtTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	return executeWithESDTTransferGate(core.BuiltInFunctionESDTTransfer, input, resolve, gate, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes this builtin's native parse.
func (e *esdtNFTTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	return executeWithESDTTransferGate(core.BuiltInFunctionESDTNFTTransfer, input, resolve, gate, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes the complete native vector.
func (e *esdtNFTMultiTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	return executeWithESDTTransferGate(core.BuiltInFunctionMultiESDTNFTTransfer, input, resolve, gate, e.processBuiltinFunction)
}

func cloneESDTTransferInput(input *vmcommon.ContractCallInput) *vmcommon.ContractCallInput {
	if input == nil {
		return nil
	}
	result := *input
	result.CallerAddr, result.RecipientAddr = bytes.Clone(input.CallerAddr), bytes.Clone(input.RecipientAddr)
	result.Arguments = cloneESDTTransferBytes(input.Arguments)
	if input.CallValue != nil {
		result.CallValue = new(big.Int).Set(input.CallValue)
	}
	result.OriginalTxHash, result.CurrentTxHash, result.PrevTxHash = bytes.Clone(input.OriginalTxHash), bytes.Clone(input.CurrentTxHash), bytes.Clone(input.PrevTxHash)
	result.TxGuardian, result.OriginalCallerAddr, result.RelayerAddr = bytes.Clone(input.TxGuardian), bytes.Clone(input.OriginalCallerAddr), bytes.Clone(input.RelayerAddr)
	if input.AsyncArguments != nil {
		async := *input.AsyncArguments
		async.CallID, async.CallerCallID, async.CallbackAsyncInitiatorCallID = bytes.Clone(async.CallID), bytes.Clone(async.CallerCallID), bytes.Clone(async.CallbackAsyncInitiatorCallID)
		result.AsyncArguments = &async
	}
	result.ESDTTransfers = cloneESDTTransferList(input.ESDTTransfers)
	return &result
}

func cloneParsedESDTTransfers(input *vmcommon.ParsedESDTTransfers) *vmcommon.ParsedESDTTransfers {
	if input == nil {
		return nil
	}
	return &vmcommon.ParsedESDTTransfers{RcvAddr: bytes.Clone(input.RcvAddr), ESDTTransfers: cloneESDTTransferList(input.ESDTTransfers), CallFunction: input.CallFunction, CallArgs: cloneESDTTransferBytes(input.CallArgs)}
}

func cloneESDTTransferList(input []*vmcommon.ESDTTransfer) []*vmcommon.ESDTTransfer {
	if input == nil {
		return nil
	}
	result := make([]*vmcommon.ESDTTransfer, len(input))
	for i, item := range input {
		if item == nil {
			continue
		}
		copy := *item
		copy.ESDTTokenName = bytes.Clone(item.ESDTTokenName)
		if item.ESDTValue != nil {
			copy.ESDTValue = new(big.Int).Set(item.ESDTValue)
		}
		result[i] = &copy
	}
	return result
}

func cloneESDTTransferBytes(input [][]byte) [][]byte {
	if input == nil {
		return nil
	}
	result := make([][]byte, len(input))
	for i := range input {
		result[i] = bytes.Clone(input[i])
	}
	return result
}
