package builtInFunctions

import (
	"bytes"
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/mock"
	"github.com/stretchr/testify/require"
)

// Synthetic admission callbacks exercise the native seam, not certificates,
// canonical context, real authority/provider admission or outer journal proof.
type qualSupplyGate struct {
	classify func(string, []byte) (bool, error)
	check    func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error
}

func (g *qualSupplyGate) ClassifySupply(f string, id []byte) (bool, error) { return g.classify(f, id) }
func (g *qualSupplyGate) CheckSupply(f string, effect vmcommon.DRWASupplyEffect, in *vmcommon.ContractCallInput) error {
	return g.check(f, effect, in)
}
func (g *qualSupplyGate) IsInterfaceNil() bool { return g == nil }

type qualSupplyNative struct {
	function       vmcommon.BuiltinFunctionWithDRWASupplyGate
	sender, system *mock.Account
	input          *vmcommon.ContractCallInput
	storage        *esdtDataStorage
	roles, saves   int
}

func qualNewSupplyNative(t *testing.T, name string, typ core.ESDTType, burnForAll bool) *qualSupplyNative {
	t.Helper()
	f := &qualSupplyNative{sender: mock.NewUserAccount(bytes.Repeat([]byte{1}, 32)), system: mock.NewUserAccount(vmcommon.SystemAccountAddress)}
	accounts := &mock.AccountsStub{LoadAccountCalled: func(address []byte) (vmcommon.AccountHandler, error) {
		if bytes.Equal(address, vmcommon.SystemAccountAddress) {
			return f.system, nil
		}
		if bytes.Equal(address, f.sender.AddressBytes()) {
			return f.sender, nil
		}
		return nil, errors.New("unexpected fixture account")
	}, SaveAccountCalled: func(vmcommon.AccountHandler) error { f.saves++; return nil }}
	settings := &mock.GlobalSettingsHandlerStub{IsBurnForAllCalled: func([]byte) bool { return burnForAll }, GetTokenTypeCalled: func([]byte) (uint32, error) { return uint32(typ), nil }}
	epochs := &mock.EnableEpochsHandlerStub{IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
		return flag == ValueLengthCheckFlag || flag == SaveToSystemAccountFlag || flag == SendAlwaysFlag || flag == DynamicEsdtFlag
	}}
	roles := &mock.ESDTRoleHandlerStub{CheckAllowedToExecuteCalled: func(vmcommon.UserAccountHandler, []byte, []byte) error { f.roles++; return nil }}
	marshaller := &mock.MarshalizerMock{}
	f.storage = createNewESDTDataStorageHandlerWithArgs(settings, accounts, epochs)
	token := []byte("TOKEN-abcdef")
	amount := big.NewInt(7)
	args := [][]byte{token, amount.Bytes()}
	var err error
	switch name {
	case core.BuiltInFunctionESDTLocalMint:
		f.function, err = NewESDTLocalMintFunc(5, marshaller, settings, roles, epochs)
	case core.BuiltInFunctionESDTLocalBurn:
		f.function, err = NewESDTLocalBurnFunc(5, marshaller, settings, roles, epochs)
	case core.BuiltInFunctionESDTBurn:
		f.function, err = NewESDTBurnFunc(5, marshaller, settings, epochs)
	case core.BuiltInFunctionESDTNFTCreate:
		amount = big.NewInt(2)
		if typ == core.NonFungibleV2 || typ == core.DynamicNFT {
			amount = big.NewInt(1)
		}
		args = [][]byte{token, amount.Bytes(), []byte("name"), big.NewInt(0).Bytes(), []byte("hash"), []byte("attrs"), []byte("uri")}
		f.function, err = NewESDTNFTCreateFunc(5, vmcommon.BaseOperationCost{}, marshaller, settings, roles, f.storage, accounts, epochs)
		require.NoError(t, saveLatestNonce(f.sender, token, 3))
	case core.BuiltInFunctionESDTNFTAddQuantity:
		args = [][]byte{token, big.NewInt(3).Bytes(), amount.Bytes()}
		f.function, err = NewESDTNFTAddQuantityFunc(5, f.storage, settings, roles, epochs)
	case core.BuiltInFunctionESDTNFTBurn:
		args = [][]byte{token, big.NewInt(3).Bytes(), amount.Bytes()}
		f.function, err = NewESDTNFTBurnFunc(5, f.storage, settings, roles)
	default:
		t.Fatal("undeclared fixture operation")
	}
	require.NoError(t, err)
	if name == core.BuiltInFunctionESDTLocalMint || name == core.BuiltInFunctionESDTLocalBurn || name == core.BuiltInFunctionESDTBurn {
		value, e := marshaller.Marshal(&esdt.ESDigitalToken{Type: uint32(core.Fungible), Value: big.NewInt(100)})
		require.NoError(t, e)
		require.NoError(t, f.sender.SaveKeyValue(append([]byte(baseESDTKeyPrefix), token...), value))
	} else if name != core.BuiltInFunctionESDTNFTCreate {
		data := &esdt.ESDigitalToken{Type: uint32(typ), Value: big.NewInt(100), TokenMetaData: &esdt.MetaData{Nonce: 3, Name: []byte("existing"), Creator: f.sender.AddressBytes()}}
		_, e := f.storage.SaveESDTNFTToken(f.sender.AddressBytes(), f.sender, append([]byte(baseESDTKeyPrefix), token...), 3, data, vmcommon.NftSaveArgs{MustUpdateAllFields: true})
		require.NoError(t, e)
		require.NoError(t, f.storage.AddToLiquiditySystemAcc(append([]byte(baseESDTKeyPrefix), token...), uint32(typ), 3, big.NewInt(100), false))
	}
	f.input = &vmcommon.ContractCallInput{Function: name, RecipientAddr: bytes.Clone(f.sender.AddressBytes()), VMInput: vmcommon.VMInput{CallerAddr: bytes.Clone(f.sender.AddressBytes()), CallValue: big.NewInt(0), GasProvided: 100000, Arguments: args}}
	if name == core.BuiltInFunctionESDTBurn {
		f.input.RecipientAddr = bytes.Clone(core.ESDTSCAddress)
	}
	f.saves = 0
	f.roles = 0
	return f
}
func (f *qualSupplyNative) resolve(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
	return f.sender, nil, nil
}
func qualSupplySnapshot(a *mock.Account) map[string][]byte {
	m := make(map[string][]byte)
	for k, v := range a.Storage {
		m[k] = bytes.Clone(v)
	}
	return m
}

func TestQualDRWASupplyGateBeforeResolution(t *testing.T) {
	f := qualNewSupplyNative(t, core.BuiltInFunctionESDTLocalMint, core.Fungible, false)
	calls := 0
	sentinel := errors.New("classification unavailable")
	resolve := func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
		calls++
		return f.sender, nil, nil
	}
	gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return false, sentinel }}
	out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, resolve, gate)
	require.ErrorIs(t, err, sentinel)
	require.Nil(t, out)
	require.Zero(t, calls)
	out, err = f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, resolve, nil)
	require.ErrorIs(t, err, ErrActionNotAllowed)
	require.Nil(t, out)
	require.Zero(t, calls)
}

func TestQualDRWASupplyGateRefusalBeforeMutation(t *testing.T) {
	for _, name := range []string{core.BuiltInFunctionESDTLocalMint, core.BuiltInFunctionESDTLocalBurn, core.BuiltInFunctionESDTNFTCreate, core.BuiltInFunctionESDTNFTAddQuantity, core.BuiltInFunctionESDTNFTBurn} {
		t.Run(name, func(t *testing.T) {
			typ := core.SemiFungible
			if name == core.BuiltInFunctionESDTLocalMint || name == core.BuiltInFunctionESDTLocalBurn {
				typ = core.Fungible
			}
			f := qualNewSupplyNative(t, name, typ, false)
			before := qualSupplySnapshot(f.sender)
			sys := qualSupplySnapshot(f.system)
			sentinel := errors.New("missing exact supply approval")
			checks := 0
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return true, nil }, check: func(fn string, e vmcommon.DRWASupplyEffect, in *vmcommon.ContractCallInput) error {
				checks++
				require.Equal(t, name, fn)
				require.Equal(t, f.sender.AddressBytes(), e.RoleAddress)
				require.Equal(t, []byte("TOKEN-abcdef"), e.TokenIdentifier)
				require.Positive(t, e.Quantity.Sign())
				require.Equal(t, f.input, in)
				require.Equal(t, before, qualSupplySnapshot(f.sender))
				require.Equal(t, sys, qualSupplySnapshot(f.system))
				return sentinel
			}}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.ErrorIs(t, err, sentinel)
			require.Nil(t, out)
			require.Equal(t, 1, checks)
			require.Positive(t, f.roles)
			require.Zero(t, f.saves)
			require.Equal(t, before, qualSupplySnapshot(f.sender))
			require.Equal(t, sys, qualSupplySnapshot(f.system))
		})
	}
}

func TestQualDRWASupplyGateGlobalBurnAndRoleBypassRefuse(t *testing.T) {
	for _, name := range []string{core.BuiltInFunctionESDTBurn, core.BuiltInFunctionESDTLocalBurn, core.BuiltInFunctionESDTNFTBurn} {
		t.Run(name, func(t *testing.T) {
			typ := core.Fungible
			if name == core.BuiltInFunctionESDTNFTBurn {
				typ = core.SemiFungible
			}
			f := qualNewSupplyNative(t, name, typ, true)
			before := qualSupplySnapshot(f.sender)
			sys := qualSupplySnapshot(f.system)
			checks := 0
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return true, nil }, check: func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error { checks++; return nil }}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.ErrorIs(t, err, ErrActionNotAllowed)
			require.Nil(t, out)
			require.Zero(t, checks)
			require.Zero(t, f.saves)
			require.Equal(t, before, qualSupplySnapshot(f.sender))
			require.Equal(t, sys, qualSupplySnapshot(f.system))
		})
	}
}

func TestQualDRWASupplyGateDetachedViewsAndNativeEffects(t *testing.T) {
	for _, name := range []string{core.BuiltInFunctionESDTLocalMint, core.BuiltInFunctionESDTLocalBurn, core.BuiltInFunctionESDTNFTCreate, core.BuiltInFunctionESDTNFTAddQuantity, core.BuiltInFunctionESDTNFTBurn} {
		t.Run(name, func(t *testing.T) {
			typ := core.SemiFungible
			if name == core.BuiltInFunctionESDTLocalMint || name == core.BuiltInFunctionESDTLocalBurn {
				typ = core.Fungible
			}
			f := qualNewSupplyNative(t, name, typ, false)
			inputBefore := cloneESDTTransferInput(f.input)
			checks := 0
			gate := &qualSupplyGate{classify: func(_ string, id []byte) (bool, error) { id[0] = 'X'; return true, nil }, check: func(_ string, e vmcommon.DRWASupplyEffect, in *vmcommon.ContractCallInput) error {
				checks++
				if name == core.BuiltInFunctionESDTNFTCreate {
					require.Equal(t, uint64(3), e.PreviousNonce)
					require.Equal(t, uint64(4), e.Nonce)
				}
				e.Quantity.SetInt64(999)
				e.TokenIdentifier[0] = 'X'
				e.RoleAddress[0] = 'X'
				in.Arguments[0][0] = 'X'
				in.Arguments[1][0] = 'X'
				return nil
			}}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.NoError(t, err)
			require.NotNil(t, out)
			require.Equal(t, vmcommon.Ok, out.ReturnCode)
			require.Equal(t, 1, checks)
			require.Equal(t, inputBefore, f.input)
			require.Equal(t, []byte("TOKEN-abcdef"), out.Logs[0].Topics[0])
			quantityIndex := 1
			if name == core.BuiltInFunctionESDTNFTAddQuantity || name == core.BuiltInFunctionESDTNFTBurn {
				quantityIndex = 2
			}
			wantQuantity := new(big.Int).SetBytes(inputBefore.Arguments[quantityIndex])
			require.Equal(t, wantQuantity.Bytes(), out.Logs[0].Topics[2])
			tokenKey := append([]byte(baseESDTKeyPrefix), []byte("TOKEN-abcdef")...)
			wantBalance := big.NewInt(107)
			switch name {
			case core.BuiltInFunctionESDTLocalBurn, core.BuiltInFunctionESDTNFTBurn:
				wantBalance = big.NewInt(93)
			case core.BuiltInFunctionESDTNFTCreate:
				tokenKey = computeESDTNFTTokenKey(tokenKey, 4)
				wantBalance = wantQuantity
				require.Equal(t, [][]byte{big.NewInt(4).Bytes()}, out.ReturnData)
			}
			if name == core.BuiltInFunctionESDTNFTAddQuantity || name == core.BuiltInFunctionESDTNFTBurn {
				tokenKey = computeESDTNFTTokenKey(tokenKey, 3)
			}
			raw, _, readErr := f.sender.RetrieveValue(tokenKey)
			require.NoError(t, readErr)
			var actual esdt.ESDigitalToken
			require.NoError(t, (&mock.MarshalizerMock{}).Unmarshal(&actual, raw))
			require.Equal(t, wantBalance, actual.Value)
		})
	}
}

func TestQualDRWASupplyGateOrdinaryNativeEquivalence(t *testing.T) {
	for _, name := range []string{core.BuiltInFunctionESDTLocalMint, core.BuiltInFunctionESDTLocalBurn, core.BuiltInFunctionESDTBurn, core.BuiltInFunctionESDTNFTCreate, core.BuiltInFunctionESDTNFTAddQuantity, core.BuiltInFunctionESDTNFTBurn} {
		t.Run(name, func(t *testing.T) {
			typ := core.SemiFungible
			if name == core.BuiltInFunctionESDTLocalMint || name == core.BuiltInFunctionESDTLocalBurn || name == core.BuiltInFunctionESDTBurn {
				typ = core.Fungible
			}
			native := qualNewSupplyNative(t, name, typ, true)
			guarded := qualNewSupplyNative(t, name, typ, true)
			checks := 0
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return false, nil }, check: func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error {
				checks++
				return errors.New("ordinary path must not request DRWA authority")
			}}
			want, we := native.function.ProcessBuiltinFunction(native.sender, nil, native.input)
			got, ge := guarded.function.ProcessBuiltinFunctionWithDRWASupplyGate(guarded.input, guarded.resolve, gate)
			require.NoError(t, we)
			require.NoError(t, ge)
			require.Equal(t, want, got)
			require.Equal(t, native.sender.Storage, guarded.sender.Storage)
			require.Equal(t, native.system.Storage, guarded.system.Storage)
			require.Equal(t, native.roles, guarded.roles)
			require.Equal(t, native.saves, guarded.saves)
			require.Zero(t, checks)
			// The native log carries the token and caller from its execution input.
			// The gated entry must publish those bytes from its own call snapshot.
			require.NotSame(t, &guarded.input.Arguments[0][0], &got.Logs[0].Topics[0][0])
			require.NotSame(t, &guarded.input.CallerAddr[0], &got.Logs[0].Address[0])
		})
	}
}

func TestQualDRWASupplyGateRequiresSuccessfulAdmission(t *testing.T) {
	for _, test := range []struct {
		name      string
		regulated bool
		want      error
	}{
		{name: "ordinary callback-free return"},
		{name: "regulated callback-free return", regulated: true, want: ErrActionNotAllowed},
	} {
		t.Run(test.name, func(t *testing.T) {
			const function = core.BuiltInFunctionESDTLocalMint
			input := &vmcommon.ContractCallInput{Function: function}
			result := &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}
			gate := &qualSupplyGate{
				classify: func(string, []byte) (bool, error) { return test.regulated, nil },
				check: func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error {
					t.Fatal("the synthetic callee does not request admission")
					return nil
				},
			}
			resolve := func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
				return nil, nil, nil
			}
			execute := func(_, _ vmcommon.UserAccountHandler, _ *vmcommon.ContractCallInput, admission *esdtSupplyAdmission) (*vmcommon.VMOutput, error) {
				require.Equal(t, test.regulated, admission != nil)
				return result, nil
			}
			out, err := executeWithDRWASupplyGate(function, input, resolve, gate, execute)
			if test.want != nil {
				require.ErrorIs(t, err, test.want)
				require.Nil(t, out)
				return
			}
			require.NoError(t, err)
			require.Same(t, result, out)
		})
	}
}

func TestQualDRWASupplyGateCreateFamiliesAndNonceExhaustion(t *testing.T) {
	for _, typ := range []core.ESDTType{core.NonFungibleV2, core.SemiFungible, core.MetaFungible, core.DynamicNFT, core.DynamicSFT, core.DynamicMeta} {
		t.Run(typ.String(), func(t *testing.T) {
			f := qualNewSupplyNative(t, core.BuiltInFunctionESDTNFTCreate, typ, false)
			checks := 0
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return true, nil }, check: func(_ string, e vmcommon.DRWASupplyEffect, _ *vmcommon.ContractCallInput) error {
				checks++
				require.Equal(t, uint32(typ), e.TokenType)
				require.Equal(t, uint64(4), e.Nonce)
				return nil
			}}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.NoError(t, err)
			require.Equal(t, vmcommon.Ok, out.ReturnCode)
			require.Equal(t, 1, checks)
			f = qualNewSupplyNative(t, core.BuiltInFunctionESDTNFTCreate, typ, false)
			require.NoError(t, saveLatestNonce(f.sender, []byte("TOKEN-abcdef"), math.MaxUint64))
			before := qualSupplySnapshot(f.sender)
			sys := qualSupplySnapshot(f.system)
			checks = 0
			out, err = f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.ErrorIs(t, err, ErrActionNotAllowed)
			require.Nil(t, out)
			require.Zero(t, checks)
			require.Equal(t, before, qualSupplySnapshot(f.sender))
			require.Equal(t, sys, qualSupplySnapshot(f.system))
		})
	}
}

func TestQualDRWASupplyGateNonPositiveNativeAmount(t *testing.T) {
	for _, name := range []string{core.BuiltInFunctionESDTNFTAddQuantity, core.BuiltInFunctionESDTNFTBurn} {
		t.Run(name, func(t *testing.T) {
			f := qualNewSupplyNative(t, name, core.SemiFungible, false)
			f.input.Arguments[2] = nil
			before := qualSupplySnapshot(f.sender)
			sys := qualSupplySnapshot(f.system)
			checks := 0
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return true, nil }, check: func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error { checks++; return nil }}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, f.resolve, gate)
			require.ErrorIs(t, err, ErrInvalidArguments)
			require.Nil(t, out)
			require.Zero(t, checks)
			require.Equal(t, before, qualSupplySnapshot(f.sender))
			require.Equal(t, sys, qualSupplySnapshot(f.system))
		})
	}
}

func TestQualDRWASupplyGateStructuralBoundaries(t *testing.T) {
	for _, mode := range []string{"nil input", "nil resolver", "wrong native selector", "resolver error"} {
		t.Run(mode, func(t *testing.T) {
			f := qualNewSupplyNative(t, core.BuiltInFunctionESDTLocalMint, core.Fungible, false)
			before := qualSupplySnapshot(f.sender)
			classified, resolved, checked := 0, 0, 0
			sentinel := errors.New("native account unavailable")
			gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { classified++; return true, nil }, check: func(string, vmcommon.DRWASupplyEffect, *vmcommon.ContractCallInput) error { checked++; return nil }}
			resolve := vmcommon.DRWASupplyAccountResolver(func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
				resolved++
				return nil, nil, sentinel
			})
			input := f.input
			want := error(ErrActionNotAllowed)
			switch mode {
			case "nil input":
				input = nil
				want = ErrNilVmInput
			case "nil resolver":
				resolve = nil
			case "wrong native selector":
				input.Function = "different"
			case "resolver error":
				want = sentinel
			}
			out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(input, resolve, gate)
			require.ErrorIs(t, err, want)
			require.Nil(t, out)
			require.Zero(t, checked)
			require.Equal(t, before, qualSupplySnapshot(f.sender))
			if mode == "resolver error" {
				require.Equal(t, 1, resolved)
			} else {
				require.Zero(t, resolved)
			}
			if mode == "nil input" || mode == "nil resolver" {
				require.Zero(t, classified)
			} else {
				require.Equal(t, 1, classified)
			}
		})
	}
}

func TestQualDRWASupplyGateBindsActualRoleAccount(t *testing.T) {
	f := qualNewSupplyNative(t, core.BuiltInFunctionESDTLocalMint, core.Fungible, false)
	foreign := mock.NewUserAccount(bytes.Repeat([]byte{2}, 32))
	before := qualSupplySnapshot(f.sender)
	other := qualSupplySnapshot(foreign)
	sentinel := errors.New("role account is not certified origin")
	checks := 0
	gate := &qualSupplyGate{classify: func(string, []byte) (bool, error) { return true, nil }, check: func(_ string, e vmcommon.DRWASupplyEffect, in *vmcommon.ContractCallInput) error {
		checks++
		require.Equal(t, foreign.AddressBytes(), e.RoleAddress)
		require.NotEqual(t, in.CallerAddr, e.RoleAddress)
		return sentinel
	}}
	resolve := func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
		return foreign, nil, nil
	}
	out, err := f.function.ProcessBuiltinFunctionWithDRWASupplyGate(f.input, resolve, gate)
	require.ErrorIs(t, err, sentinel)
	require.Nil(t, out)
	require.Equal(t, 1, checks)
	require.Equal(t, before, qualSupplySnapshot(f.sender))
	require.Equal(t, other, qualSupplySnapshot(foreign))
}
