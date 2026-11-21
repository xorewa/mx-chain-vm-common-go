package builtInFunctions

import (
	"bytes"
	"math"
	"math/big"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

// esdtSupplyAdmission lives only for this invocation. Native parse and native
// role/balance effects remain in the original builtin; this adds no journal.
type esdtSupplyAdmission struct {
	function string
	gate     vmcommon.DRWASupplyGate
	checked  bool
}

func (a *esdtSupplyAdmission) check(account vmcommon.UserAccountHandler, input *vmcommon.ContractCallInput,
	nonce, previousNonce uint64, tokenType uint32, quantity *big.Int) error {
	if a == nil {
		return nil
	}
	if check.IfNil(account) || input == nil || len(input.Arguments) == 0 || quantity == nil || quantity.Sign() <= 0 {
		return ErrInvalidArguments
	}
	if a.function == core.BuiltInFunctionESDTNFTCreate && previousNonce == math.MaxUint64 {
		return ErrActionNotAllowed
	}
	effect := vmcommon.DRWASupplyEffect{TokenIdentifier: bytes.Clone(input.Arguments[0]),
		RoleAddress: bytes.Clone(account.AddressBytes()), TokenType: tokenType,
		Nonce: nonce, PreviousNonce: previousNonce, Quantity: new(big.Int).Set(quantity)}
	if err := a.gate.CheckSupply(a.function, effect, cloneESDTTransferInput(input)); err != nil {
		return err
	}
	a.checked = true
	return nil
}

func executeWithDRWASupplyGate(function string, input *vmcommon.ContractCallInput,
	resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate,
	execute func(vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, *vmcommon.ContractCallInput, *esdtSupplyAdmission) (*vmcommon.VMOutput, error),
) (*vmcommon.VMOutput, error) {
	if resolve == nil || check.IfNil(gate) {
		return nil, ErrActionNotAllowed
	}
	if input == nil {
		return nil, ErrNilVmInput
	}
	// Capture the regulated working view before invoking any foreign callback.
	owned := cloneESDTTransferInput(input)
	var identifier []byte
	if len(owned.Arguments) != 0 {
		identifier = bytes.Clone(owned.Arguments[0])
	}
	regulated, err := gate.ClassifySupply(function, identifier)
	if err != nil {
		return nil, err
	}
	working := input
	var admission *esdtSupplyAdmission
	if regulated {
		// The global/System-SC burn path is never a second regulated supply route.
		if function == core.BuiltInFunctionESDTBurn || owned.Function != function {
			return nil, ErrActionNotAllowed
		}
		working = owned
		admission = &esdtSupplyAdmission{function: function, gate: gate}
	}
	sender, receiver, err := resolve(cloneESDTTransferInput(working), regulated)
	if err != nil {
		return nil, err
	}
	output, err := execute(sender, receiver, working, admission)
	if admission != nil {
		if err != nil {
			return nil, err
		}
		// The native caller owns rollback. Do not publish an unchecked result.
		if !admission.checked {
			return nil, ErrActionNotAllowed
		}
	}
	return output, err
}

func (e *esdtLocalMint) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTLocalMint, input, resolve, gate, e.processBuiltinFunction)
}
func (e *esdtLocalBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTLocalBurn, input, resolve, gate, e.processBuiltinFunction)
}
func (e *esdtNFTCreate) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTNFTCreate, input, resolve, gate, e.processBuiltinFunction)
}
func (e *esdtNFTAddQuantity) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTNFTAddQuantity, input, resolve, gate, e.processBuiltinFunction)
}
func (e *esdtNFTBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTNFTBurn, input, resolve, gate, e.processBuiltinFunction)
}
func (e *esdtBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionESDTBurn, input, resolve, gate,
		func(sender, receiver vmcommon.UserAccountHandler, in *vmcommon.ContractCallInput, _ *esdtSupplyAdmission) (*vmcommon.VMOutput, error) {
			return e.ProcessBuiltinFunction(sender, receiver, in)
		})
}
