package vmcommon

import "math/big"

// DRWASupplyEffect is the DRWA-defined detached view of the owning builtin's native parse.
// It is not a certificate, a caller-selected authority or a second ledger.
// PreviousNonce applies only to NFTCreate; Nonce is its actual successor.
type DRWASupplyEffect struct {
	TokenIdentifier []byte
	RoleAddress     []byte
	TokenType       uint32
	Nonce           uint64
	PreviousNonce   uint64
	Quantity        *big.Int
}

// DRWASupplyGate is the DRWA-defined operation-local native admission seam.
// The configured native owner supplies it, never transaction arguments. Its
// CheckSupply must consume the exact VerifiedDRWASupplyContext: independent
// PA/Supply approvals, current CEB, origin, action nonce, type, quantity,
// creation/metadata commitments and every applicable factor. This interface
// alone proves none of those facts and has no accepting default.
// Classification must remain valid through execution. Preparation/account
// resolution must be non-creating until CheckSupply; the owning node boundary
// owns journal rollback, SupplyState/replay, gas and output publication.
type DRWASupplyGate interface {
	ClassifySupply(function string, tokenIdentifier []byte) (bool, error)
	CheckSupply(function string, effect DRWASupplyEffect, input *ContractCallInput) error
	IsInterfaceNil() bool
}

// DRWASupplyAccountResolver is the DRWA-defined adapter for binding native accounts after classification.
// The detached input is not authority and cannot change the native parse.
type DRWASupplyAccountResolver func(input *ContractCallInput, regulated bool) (UserAccountHandler, UserAccountHandler, error)

// BuiltinFunctionWithDRWASupplyGate is a DRWA-defined extension exposing the existing native supply parse.
// Legacy BuiltinFunction remains unchanged. Native dispatch must refuse an
// unsupported regulated operation rather than fall back to that legacy entry.
type BuiltinFunctionWithDRWASupplyGate interface {
	BuiltinFunction
	ProcessBuiltinFunctionWithDRWASupplyGate(input *ContractCallInput, resolve DRWASupplyAccountResolver, gate DRWASupplyGate) (*VMOutput, error)
}
