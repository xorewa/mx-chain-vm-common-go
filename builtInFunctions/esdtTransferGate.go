package builtInFunctions

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

var (
	errInvalidESDTTransferGate         = errors.New("invalid ESDT transfer gate or account resolver")
	errUncheckedESDTTransfer           = errors.New("regulated ESDT transfer completed without admission")
	errUnavailableESDTTransferMetadata = errors.New("ESDT transfer metadata unavailable")
)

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

// singleTransferIdentifiers copies only the native identifier slot.
func singleTransferIdentifiers(input *vmcommon.ContractCallInput) ([][]byte, error) {
	if input == nil || len(input.Arguments) == 0 {
		return nil, nil
	}
	return [][]byte{bytes.Clone(input.Arguments[0])}, nil
}

func loadESDTTransferMetadata(storage vmcommon.ESDTNFTStorageHandler, key []byte, nonce uint64, data *esdt.ESDigitalToken, requireMetadata bool) error {
	metadata, err := storage.GetMetaDataFromSystemAccount(key, nonce)
	if requireMetadata {
		if err != nil {
			return err
		}
		if metadata == nil || metadata.Type == 0 {
			return errUnavailableESDTTransferMetadata
		}
	}
	if metadata != nil && metadata.Type != 0 {
		data.Type = metadata.Type
		data.TokenMetaData = metadata.TokenMetaData
		data.Reserved = metadata.Reserved
	}
	return nil
}

func executeWithESDTTransferGate(function string, input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate,
	identify func(*vmcommon.ContractCallInput) ([][]byte, error),
	execute func(vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, *vmcommon.ContractCallInput, *esdtTransferAdmission) (*vmcommon.VMOutput, error),
) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	if resolve == nil || check.IfNil(gate) {
		return nil, nil, errInvalidESDTTransferGate
	}
	// Classification and native execution share this input. Callbacks see only detached views.
	working := cloneESDTTransferInput(input)
	identifiers, err := identify(working)
	if err != nil {
		return nil, nil, err
	}
	regulated, err := gate.Classify(function, identifiers)
	if err != nil {
		return nil, nil, err
	}
	var admission *esdtTransferAdmission
	if regulated {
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
	if err == nil && admission.parsed == nil {
		return nil, nil, errUncheckedESDTTransfer
	}
	return output, cloneParsedESDTTransfers(admission.parsed), err
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes this builtin's native parse.
func (e *esdtTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	return executeWithESDTTransferGate(core.BuiltInFunctionESDTTransfer, input, resolve, gate, singleTransferIdentifiers, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes this builtin's native parse.
func (e *esdtNFTTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	return executeWithESDTTransferGate(core.BuiltInFunctionESDTNFTTransfer, input, resolve, gate, singleTransferIdentifiers, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithESDTTransferGate exposes the complete native vector.
func (e *esdtNFTMultiTransfer) ProcessBuiltinFunctionWithESDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.ESDTTransferAccountResolver, gate vmcommon.ESDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	// Use the same evaluated count policy for classification and native execution.
	var fixTransferCount bool
	identify := func(input *vmcommon.ContractCallInput) ([][]byte, error) {
		fixTransferCount = e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag)
		return e.multiTransferIdentifiers(input, &fixTransferCount)
	}
	execute := func(sender, receiver vmcommon.UserAccountHandler, input *vmcommon.ContractCallInput, admission *esdtTransferAdmission) (*vmcommon.VMOutput, error) {
		return e.processBuiltinFunction(sender, receiver, input, admission, &fixTransferCount)
	}
	return executeWithESDTTransferGate(core.BuiltInFunctionMultiESDTNFTTransfer, input, resolve, gate, identify, execute)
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
