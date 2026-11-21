package builtInFunctions

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	"github.com/multiversx/mx-chain-core-go/data/vm"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
	"github.com/multiversx/mx-chain-vm-common-go/mock"
	"github.com/stretchr/testify/require"
)

// Fixture values are EXPERIMENTAL, not production limits/prices: quantity=10,
// initial balances=100/20, gas cost=10, provided=100, locked=7, native EGLD leg=5.
// Their independent expected deltas are subtraction/addition of the input amount.
const seamFT = "ORDINARY-abcdef"
const seamNFT = "NONFUNG-abcdef"

type seamGate struct {
	regulated bool
	classify  func(string, [][]byte) (bool, error)
	check     func(string, []byte, *vmcommon.ParsedESDTTransfers, *vmcommon.ContractCallInput) error
}

func (g *seamGate) IsInterfaceNil() bool { return g == nil }
func (g *seamGate) Classify(fn string, ids [][]byte) (bool, error) {
	if g.classify != nil {
		return g.classify(fn, ids)
	}
	return g.regulated, nil
}
func (g *seamGate) CheckTransfer(fn string, source []byte, p *vmcommon.ParsedESDTTransfers, in *vmcommon.ContractCallInput) error {
	if g.check != nil {
		return g.check(fn, source, p, in)
	}
	return nil
}

// Reflection keeps this oracle fixture compilable against untouched v1.7.3.
// The baseline run invokes only the legacy method; new API checks run on the fork.
func invokeSeam(t *testing.T, builtin vmcommon.BuiltinFunction, input *vmcommon.ContractCallInput,
	resolve func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error), gate *seamGate,
) (*vmcommon.VMOutput, *vmcommon.ParsedESDTTransfers, error) {
	t.Helper()
	method := reflect.ValueOf(builtin).MethodByName("ProcessBuiltinFunctionWithESDTTransferGate")
	require.True(t, method.IsValid(), "shared parse method is required on the fork")
	resolver := reflect.ValueOf(resolve).Convert(method.Type().In(1))
	values := method.Call([]reflect.Value{reflect.ValueOf(input), resolver, reflect.ValueOf(gate)})
	var output *vmcommon.VMOutput
	var parsed *vmcommon.ParsedESDTTransfers
	var err error
	if !values[0].IsNil() {
		output = values[0].Interface().(*vmcommon.VMOutput)
	}
	if !values[1].IsNil() {
		parsed = values[1].Interface().(*vmcommon.ParsedESDTTransfers)
	}
	if !values[2].IsNil() {
		err = values[2].Interface().(error)
	}
	return output, parsed, err
}

type seamAccount struct {
	*mock.Account
	f                   *seamFixture
	consumeBalanceInput bool
}

func (a *seamAccount) AccountDataHandler() vmcommon.AccountDataHandler { return a }
func (a *seamAccount) SaveKeyValue(key, value []byte) error {
	a.f.writes++
	a.f.trace = append(a.f.trace, fmt.Sprintf("write:%x:%x:%x", a.AddressBytes(), key, value))
	return a.Account.SaveKeyValue(key, value)
}
func (a *seamAccount) AddToBalance(value *big.Int) error {
	a.f.writes++
	a.f.trace = append(a.f.trace, fmt.Sprintf("add:%x:%s", a.AddressBytes(), value))
	err := a.Account.AddToBalance(value)
	if a.consumeBalanceInput {
		value.SetInt64(0)
	}
	return err
}
func (a *seamAccount) SubFromBalance(value *big.Int) error {
	a.f.writes++
	a.f.trace = append(a.f.trace, fmt.Sprintf("sub:%x:%s", a.AddressBytes(), value))
	return a.Account.SubFromBalance(value)
}

type seamFixture struct {
	flags                       *mock.EnableEpochsHandlerStub
	builtin                     vmcommon.BuiltinFunction
	input                       *vmcommon.ContractCallInput
	source, destination, system *seamAccount
	sender, receiver            vmcommon.UserAccountHandler
	accounts                    vmcommon.AccountsAdapter
	store                       vmcommon.ESDTNFTStorageHandler
	marshal                     vmcommon.Marshalizer
	trace                       []string
	writes                      int
	side                        string
}

func newSeamFixture(t *testing.T, function, side string, modern bool) *seamFixture {
	t.Helper()
	f := &seamFixture{side: side, marshal: &mock.MarshalizerMock{}}
	f.source = &seamAccount{Account: mock.NewUserAccount(bytes.Repeat([]byte{1}, 32)), f: f}
	f.destination = &seamAccount{Account: mock.NewUserAccount(bytes.Repeat([]byte{2}, 32)), f: f}
	f.system = &seamAccount{Account: mock.NewUserAccount(vmcommon.SystemAccountAddress), f: f}
	f.source.SetBalance(100)
	f.destination.SetBalance(20)
	resolve := func(address []byte) (vmcommon.AccountHandler, error) {
		f.trace = append(f.trace, fmt.Sprintf("load:%x", address))
		for _, a := range []*seamAccount{f.source, f.destination, f.system} {
			if bytes.Equal(a.AddressBytes(), address) {
				return a, nil
			}
		}
		return nil, errors.New("missing fixture account")
	}
	f.accounts = &mock.AccountsStub{LoadAccountCalled: resolve, GetExistingAccountCalled: resolve,
		SaveAccountCalled: func(a vmcommon.AccountHandler) error {
			f.writes++
			f.trace = append(f.trace, fmt.Sprintf("save:%x", a.AddressBytes()))
			return nil
		}}
	shard := func(address []byte) uint32 {
		if bytes.Equal(address, f.destination.AddressBytes()) {
			return 1
		}
		return 0
	}
	self := uint32(0)
	if side == "receiver" {
		self = 1
	}
	coord := &mock.ShardCoordinatorStub{ComputeIdCalled: shard, SelfIdCalled: func() uint32 { return self }, SameShardCalled: func(a, b []byte) bool { return shard(a) == shard(b) }}
	flags := &mock.EnableEpochsHandlerStub{IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
		return flag == SaveToSystemAccountFlag || flag == SendAlwaysFlag || flag == ESDTNFTImprovementV1Flag || flag == EGLDInESDTMultiTransferFlag || flag == CheckTransferFlag ||
			(modern && (flag == FixCorrectSmallIntAndGasLimitsFlag || flag == CheckCorrectTokenIDForTransferRoleFlag || flag == ScToScLogEventFlag || flag == ConsistentTokensValuesLengthCheckFlag))
	}}
	f.flags = flags
	settings := &mock.GlobalSettingsHandlerStub{}
	store, err := NewESDTDataStorage(ArgsNewESDTDataStorage{Accounts: f.accounts, GlobalSettingsHandler: settings, Marshalizer: f.marshal, EnableEpochsHandler: flags, ShardCoordinator: coord})
	require.NoError(t, err)
	f.store = store
	for _, a := range []*seamAccount{f.source, f.destination, f.system} {
		balance := int64(100)
		if a == f.destination {
			balance = 20
		}
		if a == f.system {
			balance = 120
		}
		for _, nonce := range []uint64{0, 1} {
			name := seamFT
			typ := uint32(core.Fungible)
			var metadata *esdt.MetaData
			if nonce == 1 {
				name = seamNFT
				typ = uint32(core.SemiFungible)
				metadata = &esdt.MetaData{Nonce: 1, Name: []byte("metadata"), URIs: [][]byte{[]byte("uri")}}
			}
			raw, e := f.marshal.Marshal(&esdt.ESDigitalToken{Type: typ, Value: big.NewInt(balance), TokenMetaData: metadata})
			require.NoError(t, e)
			a.Storage[string(computeESDTNFTTokenKey([]byte(baseESDTKeyPrefix+name), nonce))] = raw
		}
	}
	payload, err := f.marshal.Marshal(&esdt.ESDigitalToken{Type: uint32(core.SemiFungible), Value: big.NewInt(10), TokenMetaData: &esdt.MetaData{Nonce: 1, Name: []byte("metadata"), URIs: [][]byte{[]byte("uri")}}})
	require.NoError(t, err)
	f.input = &vmcommon.ContractCallInput{VMInput: vmcommon.VMInput{CallerAddr: bytes.Clone(f.source.AddressBytes()), CallValue: big.NewInt(0), GasProvided: 100, GasLocked: 7}, RecipientAddr: bytes.Clone(f.destination.AddressBytes()), Function: function}
	if side == "source" {
		f.sender = f.source
	} else {
		f.receiver = f.destination
	}
	switch function {
	case core.BuiltInFunctionESDTTransfer:
		f.input.Arguments = [][]byte{[]byte(seamFT), {10}}
		f.builtin, err = NewESDTTransferFunc(10, f.marshal, settings, coord, &mock.ESDTRoleHandlerStub{}, flags)
	case core.BuiltInFunctionESDTNFTTransfer:
		f.input.Arguments = [][]byte{[]byte(seamNFT), {1}, {10}, payload}
		if side == "source" {
			f.input.RecipientAddr = bytes.Clone(f.source.AddressBytes())
			f.input.Arguments[3] = bytes.Clone(f.destination.AddressBytes())
		}
		f.builtin, err = NewESDTNFTTransferFunc(10, f.marshal, settings, f.accounts, coord, vmcommon.BaseOperationCost{}, &mock.ESDTRoleHandlerStub{}, store, flags)
	case core.BuiltInFunctionMultiESDTNFTTransfer:
		f.input.Arguments = [][]byte{{3}, []byte(seamFT), {0}, {10}, []byte(seamNFT), {1}, payload, []byte(vmcommon.EGLDIdentifier), {0}, {5}}
		if side == "source" {
			f.input.RecipientAddr = bytes.Clone(f.source.AddressBytes())
			f.input.Arguments = [][]byte{bytes.Clone(f.destination.AddressBytes()), {3}, []byte(seamFT), {0}, {10}, []byte(seamNFT), {1}, {10}, []byte(vmcommon.EGLDIdentifier), {0}, {5}}
		}
		f.builtin, err = NewESDTNFTMultiTransferFunc(10, f.marshal, settings, f.accounts, coord, vmcommon.BaseOperationCost{}, flags, &mock.ESDTRoleHandlerStub{}, store)
	}
	require.NoError(t, err)
	require.NotNil(t, f.builtin)
	payable, found := f.builtin.(interface {
		SetPayableChecker(vmcommon.PayableChecker) error
	})
	require.True(t, found)
	require.NoError(t, payable.SetPayableChecker(&mock.PayableHandlerStub{}))
	f.trace = nil
	f.writes = 0
	return f
}
func (f *seamFixture) resolve(_ *vmcommon.ContractCallInput, _ bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
	return f.sender, f.receiver, nil
}
func (f *seamFixture) snapshot(t *testing.T, output *vmcommon.VMOutput, err error) []byte {
	t.Helper()
	message := ""
	if err != nil {
		message = err.Error()
	}
	value := struct {
		Output                      *vmcommon.VMOutput
		Error                       string
		Source, Destination, System *mock.Account
		Trace                       []string
		Input                       *vmcommon.ContractCallInput
	}{output, message, f.source.Account, f.destination.Account, f.system.Account, f.trace, f.input}
	raw, e := json.Marshal(value)
	require.NoError(t, e)
	return raw
}

func TestESDTTransferGateOrdinaryDifferential(t *testing.T) {
	for _, function := range []string{core.BuiltInFunctionESDTTransfer, core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		for _, side := range []string{"source", "receiver"} {
			for _, modern := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/modern=%t", function, side, modern), func(t *testing.T) {
					old := newSeamFixture(t, function, side, modern)
					fresh := newSeamFixture(t, function, side, modern)
					output, err := old.builtin.ProcessBuiltinFunction(old.sender, old.receiver, old.input)
					gate := &seamGate{}
					if function == core.BuiltInFunctionMultiESDTNFTTransfer {
						gate.classify = func(_ string, identifiers [][]byte) (bool, error) {
							require.Equal(t, [][]byte{[]byte(seamFT), []byte(seamNFT), []byte(vmcommon.EGLDIdentifier)}, identifiers)
							return false, nil
						}
					}
					got, parsed, gotErr := invokeSeam(t, fresh.builtin, fresh.input, fresh.resolve, gate)
					require.Nil(t, parsed, "ordinary native arm must stay lazy")
					require.Equal(t, string(old.snapshot(t, output, err)), string(fresh.snapshot(t, got, gotErr)))
				})
			}
		}
	}
}

func TestESDTTransferGateOrdinaryReceiverCountBinding(t *testing.T) {
	for _, modern := range []bool{false, true} {
		t.Run(fmt.Sprintf("modern=%t", modern), func(t *testing.T) {
			native := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", modern)
			gated := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", modern)
			want, err := native.builtin.ProcessBuiltinFunction(native.sender, native.receiver, native.input)
			require.NoError(t, err)

			flagReads := 0
			active := gated.flags.IsFlagEnabledCalled
			gated.flags.IsFlagEnabledCalled = func(flag core.EnableEpochFlag) bool {
				if flag == FixCorrectSmallIntAndGasLimitsFlag {
					flagReads++
				}
				return active(flag)
			}
			classifications, payableChecks := 0, 0
			gate := &seamGate{classify: func(_ string, identifiers [][]byte) (bool, error) {
				classifications++
				require.Equal(t, 1, flagReads)
				require.Equal(t, [][]byte{[]byte(seamFT), []byte(seamNFT), []byte(vmcommon.EGLDIdentifier)}, identifiers)
				return false, nil
			}}
			builtin := gated.builtin.(*esdtNFTMultiTransfer)
			require.NoError(t, builtin.SetPayableChecker(&mock.PayableHandlerStub{
				CheckPayableCalled: func(_ *vmcommon.ContractCallInput, _ []byte, minArgs int) error {
					payableChecks++
					require.Equal(t, 1, flagReads, "execution must reuse the era flag for the count")
					require.Equal(t, 10, minArgs, "one count field and three fields per leg")
					return nil
				},
			}))

			got, parsed, err := invokeSeam(t, gated.builtin, gated.input, gated.resolve, gate)
			require.NoError(t, err)
			require.Nil(t, parsed)
			require.Equal(t, 1, classifications)
			require.Equal(t, 1, payableChecks)
			require.Equal(t, native.snapshot(t, want, nil), gated.snapshot(t, got, nil))
		})
	}
}

// The account owns its balance input after AddToBalance. The event owns its
// own amount, regardless of whether native logging serializes now or later.
func TestESDTTransferGateOrdinaryReceiverAmountOwnership(t *testing.T) {
	entry := os.Getenv("S1_TRANSFER_ENTRY")
	if entry == "" {
		entry = "legacy"
	}
	for _, modern := range []bool{false, true} {
		t.Run(fmt.Sprintf("modern=%t", modern), func(t *testing.T) {
			f := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", modern)
			f.destination.consumeBalanceInput = true

			var output *vmcommon.VMOutput
			var err error
			if entry == "legacy" {
				output, err = f.builtin.ProcessBuiltinFunction(f.sender, f.receiver, f.input)
			} else {
				var parsed *vmcommon.ParsedESDTTransfers
				output, parsed, err = invokeSeam(t, f.builtin, f.input, f.resolve, &seamGate{})
				require.Nil(t, parsed)
			}
			require.NoError(t, err)
			require.Equal(t, big.NewInt(25), f.destination.GetBalance())
			if modern {
				require.Len(t, output.Logs, 1)
				require.Len(t, output.Logs[0].Topics, 10)
				require.Equal(t, []byte(vmcommon.EGLDIdentifier), output.Logs[0].Topics[6])
				require.Equal(t, []byte{5}, output.Logs[0].Topics[8])
			} else {
				require.Len(t, output.Logs, 3)
				require.Equal(t, []byte(vmcommon.EGLDIdentifier), output.Logs[2].Topics[0])
				require.Equal(t, []byte{5}, output.Logs[2].Topics[2])
			}
			t.Log("NATIVE_SNAPSHOT " + base64.StdEncoding.EncodeToString(f.snapshot(t, output, err)))
		})
	}
}

func TestESDTTransferGateRejectsBeforeAnyNativeWrite(t *testing.T) {
	denial := errors.New("fixture policy denial")
	for _, function := range []string{core.BuiltInFunctionESDTTransfer, core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		for _, side := range []string{"source", "receiver"} {
			t.Run(function+"/"+side, func(t *testing.T) {
				f := newSeamFixture(t, function, side, true)
				called := 0
				gate := &seamGate{regulated: true, check: func(fn string, source []byte, p *vmcommon.ParsedESDTTransfers, in *vmcommon.ContractCallInput) error {
					called++
					require.Equal(t, 0, f.writes)
					require.Equal(t, function, fn)
					require.Equal(t, f.source.AddressBytes(), source)
					require.Equal(t, f.destination.AddressBytes(), p.RcvAddr)
					expected := 1
					if function == core.BuiltInFunctionMultiESDTNFTTransfer {
						expected = 3
					}
					require.Len(t, p.ESDTTransfers, expected)
					if expected == 3 {
						require.Equal(t, vmcommon.EGLDIdentifier, string(p.ESDTTransfers[2].ESDTTokenName))
						require.Equal(t, big.NewInt(5), p.ESDTTransfers[2].ESDTValue)
					}
					return denial
				}}
				output, _, err := invokeSeam(t, f.builtin, f.input, f.resolve, gate)
				require.ErrorIs(t, err, denial)
				require.Nil(t, output)
				require.Equal(t, 1, called)
				require.Zero(t, f.writes)
			})
		}
	}
}

func TestESDTTransferGateSuccessfulEffectMatchesNative(t *testing.T) {
	for _, function := range []string{core.BuiltInFunctionESDTTransfer, core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		for _, side := range []string{"source", "receiver"} {
			t.Run(function+"/"+side, func(t *testing.T) {
				old, fresh := newSeamFixture(t, function, side, true), newSeamFixture(t, function, side, true)
				output, err := old.builtin.ProcessBuiltinFunction(old.sender, old.receiver, old.input)
				require.NoError(t, err, "fixture must exercise a native successful effect")
				calls := 0
				got, parsed, gotErr := invokeSeam(t, fresh.builtin, fresh.input, fresh.resolve, &seamGate{regulated: true, check: func(_ string, _ []byte, _ *vmcommon.ParsedESDTTransfers, _ *vmcommon.ContractCallInput) error {
					calls++
					require.Zero(t, fresh.writes)
					return nil
				}})
				require.NoError(t, gotErr)
				require.Equal(t, 1, calls)
				require.NotNil(t, parsed)
				// Gated metadata/type preparation adds read-only native reads.
				// Compare every observable effect/output; ordinary differential
				// above additionally compares exact native account-call traces.
				old.trace = nil
				fresh.trace = nil
				require.Equal(t, string(old.snapshot(t, output, err)), string(fresh.snapshot(t, got, gotErr)))
			})
		}
	}
}

func TestESDTTransferGateUsesEffectiveNFTQuantityAndDetachedViews(t *testing.T) {
	f := newSeamFixture(t, core.BuiltInFunctionESDTNFTTransfer, "receiver", true)
	// Raw native log quantity differs from decoded transfer Value. Preserve both.
	f.input.Arguments[2] = []byte{77}
	f.input.Arguments = append(f.input.Arguments, []byte("trailing"), []byte("argument"))
	f.input.AsyncArguments = &vmcommon.AsyncArguments{CallID: []byte("call"), CallerCallID: []byte("caller"), CallbackAsyncInitiatorCallID: []byte("initiator")}
	f.input.OriginalTxHash = []byte("original")
	f.input.CurrentTxHash = []byte("current")
	f.input.PrevTxHash = []byte("previous")
	f.input.TxGuardian = []byte("guardian")
	f.input.OriginalCallerAddr = []byte("originalCaller")
	f.input.RelayerAddr = []byte("relayer")
	f.input.ESDTTransfers = []*vmcommon.ESDTTransfer{{ESDTTokenName: []byte("untrusted"), ESDTValue: big.NewInt(999)}}
	expected := newSeamFixture(t, core.BuiltInFunctionESDTNFTTransfer, "receiver", true)
	inputBytes, copyErr := json.Marshal(f.input)
	require.NoError(t, copyErr)
	require.NoError(t, json.Unmarshal(inputBytes, expected.input))
	expectedOutput, expectedError := expected.builtin.ProcessBuiltinFunction(expected.sender, expected.receiver, expected.input)
	require.NoError(t, expectedError)
	var view *vmcommon.ParsedESDTTransfers
	gate := &seamGate{regulated: true, classify: func(_ string, ids [][]byte) (bool, error) { ids[0][0] ^= 1; return true, nil }, check: func(_ string, source []byte, p *vmcommon.ParsedESDTTransfers, in *vmcommon.ContractCallInput) error {
		require.Zero(t, f.writes)
		require.Equal(t, big.NewInt(10), p.ESDTTransfers[0].ESDTValue)
		require.Equal(t, "trailing", p.CallFunction)
		require.Equal(t, []byte("argument"), p.CallArgs[0])
		p.CallArgs[0][0] ^= 1
		view = p
		p.ESDTTransfers[0].ESDTValue.SetInt64(999)
		p.ESDTTransfers[0].ESDTTokenName[0] ^= 1
		p.RcvAddr[0] ^= 1
		source[0] ^= 1
		in.Arguments[0][0] ^= 1
		in.CallValue.SetInt64(999)
		in.CallerAddr[0] ^= 1
		in.RecipientAddr[0] ^= 1
		in.AsyncArguments.CallID[0] ^= 1
		in.AsyncArguments.CallerCallID[0] ^= 1
		in.AsyncArguments.CallbackAsyncInitiatorCallID[0] ^= 1
		in.OriginalTxHash[0] ^= 1
		in.CurrentTxHash[0] ^= 1
		in.PrevTxHash[0] ^= 1
		in.TxGuardian[0] ^= 1
		in.OriginalCallerAddr[0] ^= 1
		in.RelayerAddr[0] ^= 1
		in.ESDTTransfers[0].ESDTValue.SetInt64(1)
		return nil
	}}
	output, parsed, err := invokeSeam(t, f.builtin, f.input, f.resolve, gate)
	require.NoError(t, err)
	require.NotNil(t, view)
	require.Equal(t, big.NewInt(10), parsed.ESDTTransfers[0].ESDTValue)
	require.Equal(t, f.destination.AddressBytes(), parsed.RcvAddr)
	require.Equal(t, []byte(seamNFT), parsed.ESDTTransfers[0].ESDTTokenName)
	require.Equal(t, expectedOutput, output, "callback input mutation must not change any native output")
	require.Equal(t, expected.destination.Account, f.destination.Account)
	require.Equal(t, expected.system.Account, f.system.Account)

	data, _, err := f.store.GetESDTNFTTokenOnDestination(f.destination, []byte(baseESDTKeyPrefix+seamNFT), 1)
	require.NoError(t, err)
	require.Equal(t, big.NewInt(30), data.Value)
	require.Equal(t, []byte{77}, output.Logs[len(output.Logs)-1].Topics[2])
	require.Equal(t, big.NewInt(0), f.input.CallValue)
	require.Equal(t, []byte("call"), f.input.AsyncArguments.CallID)
	require.Equal(t, big.NewInt(999), f.input.ESDTTransfers[0].ESDTValue)
}

func TestESDTTransferGateLateMalformedLegHasNoNativePrefix(t *testing.T) {
	f := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", true)
	f.input.Arguments[6] = bytes.Repeat([]byte{255}, vmcommon.MaxLengthForValueToOptTransfer+1)
	called := 0
	_, _, err := invokeSeam(t, f.builtin, f.input, f.resolve, &seamGate{regulated: true, check: func(string, []byte, *vmcommon.ParsedESDTTransfers, *vmcommon.ContractCallInput) error {
		called++
		return nil
	}})
	require.Error(t, err)
	require.Zero(t, called)
	require.Zero(t, f.writes, "preparation must precede the first ordinary/regulated/EGLD write")
}

func TestESDTTransferGateOrdinaryLateMalformedPreservesFirstError(t *testing.T) {
	makeFixture := func() *seamFixture {
		f := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", true)
		raw, e := f.marshal.Marshal(&esdt.ESDigitalToken{Value: big.NewInt(20), Properties: (&ESDTUserMetadata{Frozen: true}).ToBytes()})
		require.NoError(t, e)
		f.destination.Storage[baseESDTKeyPrefix+seamFT] = raw
		f.input.Arguments[6] = bytes.Repeat([]byte{255}, vmcommon.MaxLengthForValueToOptTransfer+1)
		return f
	}
	a, b := makeFixture(), makeFixture()
	old, err := a.builtin.ProcessBuiltinFunction(a.sender, a.receiver, a.input)
	require.ErrorIs(t, err, ErrESDTIsFrozenForAccount)
	got, _, gotErr := invokeSeam(t, b.builtin, b.input, b.resolve, &seamGate{})
	require.ErrorIs(t, gotErr, ErrESDTIsFrozenForAccount)
	require.Equal(t, string(a.snapshot(t, old, err)), string(b.snapshot(t, got, gotErr)))
}

func TestESDTTransferGateDuplicateLegReadsSequentialBalances(t *testing.T) {
	f := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "source", true)
	f.input.Arguments = [][]byte{bytes.Clone(f.destination.AddressBytes()), {2}, []byte(seamFT), {0}, {60}, []byte(seamFT), {0}, {50}}
	calls := 0
	_, parsed, err := invokeSeam(t, f.builtin, f.input, f.resolve, &seamGate{regulated: true, check: func(_ string, _ []byte, p *vmcommon.ParsedESDTTransfers, _ *vmcommon.ContractCallInput) error {
		calls++
		require.Zero(t, f.writes)
		require.Len(t, p.ESDTTransfers, 2)
		return nil
	}})
	require.Error(t, err)
	require.Equal(t, 1, calls)
	require.Len(t, parsed.ESDTTransfers, 2)
	data, e := getESDTDataFromKey(f.source, []byte(baseESDTKeyPrefix+seamFT), f.marshal)
	require.NoError(t, e)
	require.Equal(t, big.NewInt(40), data.Value)
	// The module owns no rollback. The node's B owner must revert this native
	// post-admission failure; never count this prefix as an accepted route.
}

func TestESDTTransferGateResolverClassifierAndNilFailures(t *testing.T) {
	f := newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "source", true)
	denial := errors.New("fixture dependency error")
	resolved := 0
	resolver := func(*vmcommon.ContractCallInput, bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
		resolved++
		return nil, nil, denial
	}
	_, _, err := invokeSeam(t, f.builtin, f.input, resolver, &seamGate{classify: func(string, [][]byte) (bool, error) { return false, denial }})
	require.ErrorIs(t, err, denial)
	require.Zero(t, resolved)
	_, _, err = invokeSeam(t, f.builtin, f.input, resolver, &seamGate{regulated: true})
	require.ErrorIs(t, err, denial)
	require.Equal(t, 1, resolved)
	require.Zero(t, f.writes)
	_, _, err = invokeSeam(t, f.builtin, f.input, f.resolve, nil)
	require.Error(t, err)
	require.Zero(t, f.writes)
	_, _, err = invokeSeam(t, f.builtin, f.input, nil, &seamGate{})
	require.Error(t, err)
	_, _, err = invokeSeam(t, f.builtin, nil, f.resolve, &seamGate{})
	require.ErrorIs(t, err, ErrNilVmInput)
}

func TestESDTTransferGateCompactDynamicMetadata(t *testing.T) {
	for _, function := range []string{core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		t.Run(function, func(t *testing.T) {
			f := newSeamFixture(t, function, "receiver", true)
			before := f.flags.IsFlagEnabledCalled
			f.flags.IsFlagEnabledCalled = func(flag core.EnableEpochFlag) bool { return flag == DynamicEsdtFlag || before(flag) }
			index, expectedLegs := 0, 1
			if function == core.BuiltInFunctionESDTNFTTransfer {
				f.input.Arguments[3] = []byte{0}
			} else {
				f.input.Arguments[6] = []byte{10}
				index = 1
				expectedLegs = 3
			}
			calls := 0
			_, parsed, err := invokeSeam(t, f.builtin, f.input, f.resolve, &seamGate{regulated: true, check: func(_ string, _ []byte, p *vmcommon.ParsedESDTTransfers, _ *vmcommon.ContractCallInput) error {
				calls++
				require.Zero(t, f.writes)
				require.Equal(t, uint32(core.SemiFungible), p.ESDTTransfers[index].ESDTTokenType)
				require.Equal(t, big.NewInt(10), p.ESDTTransfers[index].ESDTValue)
				return nil
			}})
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.Len(t, parsed.ESDTTransfers, expectedLegs)
			data, _, err := f.store.GetESDTNFTTokenOnDestination(f.destination, []byte(baseESDTKeyPrefix+seamNFT), 1)
			require.NoError(t, err)
			require.Equal(t, big.NewInt(30), data.Value)
			require.Equal(t, []byte("metadata"), data.TokenMetaData.Name)
		})
	}
}

func TestESDTTransferGateMalformedIdentifierPrefixPreservesNativeError(t *testing.T) {
	for _, args := range [][][]byte{nil, {{1}}, {{0}}, {{255}}, {{255, 255, 255, 255, 255, 255, 255, 255, 255}}, {{2}, []byte(seamFT), {0}, {10}}} {
		a, b := newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", true), newSeamFixture(t, core.BuiltInFunctionMultiESDTNFTTransfer, "receiver", true)
		a.input.Arguments = args
		b.input.Arguments = args
		old, err := a.builtin.ProcessBuiltinFunction(a.sender, a.receiver, a.input)
		output, _, gotErr := invokeSeam(t, b.builtin, b.input, b.resolve, &seamGate{})
		require.Error(t, err)
		require.Equal(t, string(a.snapshot(t, old, err)), string(b.snapshot(t, output, gotErr)))
	}
}

func TestESDTTransferGateIncompleteReceiverIdentifierBounds(t *testing.T) {
	// The optional entry uses this post-parse check for both receiver-shard
	// and sender-shard layouts. Pass the count and available argument slots after
	// the layout's prefix, without constructing either input vector.
	require.NoError(t, checkMultiTransferIdentifierBounds(1, 3))
	err := checkMultiTransferIdentifierBounds(2, 5)
	require.ErrorIs(t, err, ErrInvalidArguments)
	require.EqualError(t, err, "invalid arguments to process built-in function, invalid number of arguments")
}

func TestESDTTransferGateConcurrentCallsKeepOperationViewsSeparate(t *testing.T) {
	common := newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "receiver", true)
	var wait sync.WaitGroup
	for i := 0; i < 16; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			f := newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "receiver", true)
			calls := 0
			_, p, err := invokeSeam(t, common.builtin, f.input, f.resolve, &seamGate{regulated: true, check: func(_ string, _ []byte, p *vmcommon.ParsedESDTTransfers, _ *vmcommon.ContractCallInput) error {
				calls++
				require.Zero(t, f.writes)
				p.ESDTTransfers[0].ESDTValue.SetInt64(999)
				return nil
			}})
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.Equal(t, big.NewInt(10), p.ESDTTransfers[0].ESDTValue)
			data, e := getESDTDataFromKey(f.destination, []byte(baseESDTKeyPrefix+seamFT), f.marshal)
			require.NoError(t, e)
			require.Equal(t, big.NewInt(30), data.Value)
		}()
	}
	wait.Wait()
}

func FuzzESDTTransferGateOrdinaryQuantity(f *testing.F) {
	f.Add([]byte{0})
	f.Add([]byte{1})
	f.Add([]byte{10})
	f.Add(bytes.Repeat([]byte{255}, 101))
	f.Fuzz(func(t *testing.T, value []byte) {
		// Experimental bounded hostile fixture, not a production parser limit.
		if len(value) > 128 {
			t.Skip()
		}
		a, b := newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "receiver", true), newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "receiver", true)
		a.input.Arguments[1] = bytes.Clone(value)
		b.input.Arguments[1] = bytes.Clone(value)
		old, err := a.builtin.ProcessBuiltinFunction(a.sender, a.receiver, a.input)
		got, _, gotErr := invokeSeam(t, b.builtin, b.input, b.resolve, &seamGate{})
		require.Equal(t, string(a.snapshot(t, old, err)), string(b.snapshot(t, got, gotErr)))
	})
}

// This source is overlaid onto untouched v1.7.3 for the independent native
// differential. S1_TRANSFER_ENTRY selects only a test driver, never production.
func TestESDTTransferGateNativeSnapshot(t *testing.T) {
	entry := os.Getenv("S1_TRANSFER_ENTRY")
	if entry == "" {
		entry = "legacy"
	}
	for _, function := range []string{core.BuiltInFunctionESDTTransfer, core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		for _, side := range []string{"source", "receiver"} {
			for _, modern := range []bool{false, true} {
				for _, variant := range []string{"success", "zero", "gas", "return", "callback", "malformed", "duplicate", "sc-call", "sc-source"} {
					t.Run(fmt.Sprintf("%s/%s/modern=%t/%s", function, side, modern, variant), func(t *testing.T) {
						f := newSeamFixture(t, function, side, modern)
						switch variant {
						case "zero":
							i := 1
							if function == core.BuiltInFunctionESDTNFTTransfer {
								i = 2
							}
							if function == core.BuiltInFunctionMultiESDTNFTTransfer {
								i = 3
								if side == "source" {
									i = 4
								}
							}
							f.input.Arguments[i] = []byte{0}
						case "gas":
							f.input.GasProvided = 0
						case "return":
							f.input.ReturnCallAfterError = true
						case "callback":
							f.input.CallType = vm.AsynchronousCallBack
						case "malformed":
							if function == core.BuiltInFunctionESDTTransfer {
								f.input.Arguments = nil
							} else if function == core.BuiltInFunctionESDTNFTTransfer {
								f.input.Arguments = f.input.Arguments[:2]
							} else if side == "receiver" {
								f.input.Arguments[6] = bytes.Repeat([]byte{255}, vmcommon.MaxLengthForValueToOptTransfer+1)
							} else {
								f.input.Arguments = f.input.Arguments[:4]
							}
						case "sc-call":
							f.destination.Address = make([]byte, 32)
							f.destination.Address[31] = 2
							if side == "source" && function == core.BuiltInFunctionESDTNFTTransfer {
								f.input.Arguments[3] = bytes.Clone(f.destination.AddressBytes())
							} else if side == "source" && function == core.BuiltInFunctionMultiESDTNFTTransfer {
								f.input.Arguments[0] = bytes.Clone(f.destination.AddressBytes())
							} else {
								f.input.RecipientAddr = bytes.Clone(f.destination.AddressBytes())
							}
							f.input.Arguments = append(f.input.Arguments, []byte("target"), []byte("argument"))
						case "sc-source":
							f.source.Address = make([]byte, 32)
							f.source.Address[31] = 1
							f.input.CallerAddr = bytes.Clone(f.source.AddressBytes())
							if side == "source" && function != core.BuiltInFunctionESDTTransfer {
								f.input.RecipientAddr = bytes.Clone(f.source.AddressBytes())
							}
						case "duplicate":
							if function == core.BuiltInFunctionMultiESDTNFTTransfer {
								if side == "source" {
									f.input.Arguments = [][]byte{bytes.Clone(f.destination.AddressBytes()), {2}, []byte(seamFT), {0}, {60}, []byte(seamFT), {0}, {50}}
								} else {
									f.input.Arguments = [][]byte{{2}, []byte(seamFT), {0}, {60}, []byte(seamFT), {0}, {50}}
								}
							}
						}
						var output *vmcommon.VMOutput
						var err error
						if entry == "legacy" {
							output, err = f.builtin.ProcessBuiltinFunction(f.sender, f.receiver, f.input)
						} else {
							output, _, err = invokeSeam(t, f.builtin, f.input, f.resolve, &seamGate{})
						}
						t.Log("NATIVE_SNAPSHOT " + base64.StdEncoding.EncodeToString(f.snapshot(t, output, err)))
					})
				}
			}
		}
	}
}

func TestESDTTransferGateBindsInputBeforeCallbacks(t *testing.T) {
	fixture := newSeamFixture(t, core.BuiltInFunctionESDTTransfer, "same", true)
	input := fixture.input
	expected := cloneESDTTransferInput(input)
	var validated *vmcommon.ContractCallInput
	gate := &seamGate{classify: func(_ string, identifiers [][]byte) (bool, error) {
		require.NotNil(t, validated)
		require.Equal(t, [][]byte{expected.Arguments[0]}, identifiers)
		return false, nil
	}}

	output, parsed, err := executeWithESDTTransferGate(input.Function, input,
		func(view *vmcommon.ContractCallInput, regulated bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
			require.False(t, regulated)
			require.NotSame(t, validated, view)
			require.Equal(t, expected, view)
			return fixture.sender, fixture.receiver, nil
		}, gate,
		func(working *vmcommon.ContractCallInput) ([][]byte, error) {
			require.NotSame(t, input, working, "validation must start on an owned input")
			require.Equal(t, expected, working)
			require.NotSame(t, &input.Arguments[0][0], &working.Arguments[0][0])
			validated = working
			return singleTransferIdentifiers(working)
		},
		func(sender, receiver vmcommon.UserAccountHandler, working *vmcommon.ContractCallInput, admission *esdtTransferAdmission) (*vmcommon.VMOutput, error) {
			require.Same(t, validated, working)
			require.Equal(t, expected, working)
			require.True(t, sender == fixture.sender)
			require.Same(t, fixture.receiver, receiver)
			require.Nil(t, admission)
			return &vmcommon.VMOutput{ReturnCode: vmcommon.Ok}, nil
		},
	)
	require.NoError(t, err)
	require.Equal(t, vmcommon.Ok, output.ReturnCode)
	require.Nil(t, parsed)
	require.Equal(t, expected, input)
}

type seamMetadataStorage struct {
	vmcommon.ESDTNFTStorageHandler
	metadata *esdt.ESDigitalToken
	err      error
	reads    int
}

func (s *seamMetadataStorage) GetMetaDataFromSystemAccount(_ []byte, _ uint64) (*esdt.ESDigitalToken, error) {
	s.reads++
	return s.metadata, s.err
}

func TestESDTTransferGateCompactMetadataUnavailable(t *testing.T) {
	unreadable := errors.New("synthetic metadata read error")
	unexpectedCheck := errors.New("metadata preparation must precede admission")
	cases := []struct {
		name          string
		dynamic       bool
		metadata      *esdt.ESDigitalToken
		err           error
		wantErr       error
		metadataReads int
	}{
		{name: "unreadable", dynamic: true, err: unreadable, wantErr: unreadable, metadataReads: 1},
		{name: "missing", dynamic: true, wantErr: errUnavailableESDTTransferMetadata, metadataReads: 1},
		{name: "untyped", dynamic: true, metadata: &esdt.ESDigitalToken{}, wantErr: errUnavailableESDTTransferMetadata, metadataReads: 1},
		{name: "dynamic_disabled", wantErr: errUnavailableESDTTransferMetadata},
	}

	for _, function := range []string{core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		t.Run(function, func(t *testing.T) {
			for _, testCase := range cases {
				t.Run(testCase.name, func(t *testing.T) {
					fixture := newSeamFixture(t, function, "receiver", true)
					active := fixture.flags.IsFlagEnabledCalled
					fixture.flags.IsFlagEnabledCalled = func(flag core.EnableEpochFlag) bool {
						if flag == DynamicEsdtFlag {
							return testCase.dynamic
						}
						return active(flag)
					}
					storage := &seamMetadataStorage{ESDTNFTStorageHandler: fixture.store, metadata: testCase.metadata, err: testCase.err}
					switch builtin := fixture.builtin.(type) {
					case *esdtNFTTransfer:
						fixture.input.Arguments[3] = []byte{0}
						builtin.esdtStorageHandler = storage
					case *esdtNFTMultiTransfer:
						fixture.input.Arguments[6] = []byte{10}
						builtin.esdtStorageHandler = storage
					default:
						t.Fatalf("unexpected builtin %T", builtin)
					}
					checks := 0
					gate := &seamGate{regulated: true, check: func(string, []byte, *vmcommon.ParsedESDTTransfers, *vmcommon.ContractCallInput) error {
						checks++
						return unexpectedCheck
					}}

					output, parsed, err := invokeSeam(t, fixture.builtin, fixture.input, fixture.resolve, gate)
					require.ErrorIs(t, err, testCase.wantErr)
					require.Nil(t, output)
					require.Nil(t, parsed)
					require.Equal(t, testCase.metadataReads, storage.reads)
					require.Zero(t, checks)
					require.Zero(t, fixture.writes)
				})
			}
		})
	}
}

func TestESDTTransferGateSenderAccountUnavailable(t *testing.T) {
	unexpectedRead := errors.New("sender account is required before a token read")
	for _, function := range []string{core.BuiltInFunctionESDTNFTTransfer, core.BuiltInFunctionMultiESDTNFTTransfer} {
		t.Run(function, func(t *testing.T) {
			f := newSeamFixture(t, function, "source", true)
			reads := 0
			storage := &mock.ESDTNFTStorageHandlerStub{
				GetESDTNFTTokenOnSenderCalled: func(vmcommon.UserAccountHandler, []byte, uint64) (*esdt.ESDigitalToken, error) {
					reads++
					return nil, unexpectedRead
				},
			}
			switch builtin := f.builtin.(type) {
			case *esdtNFTTransfer:
				builtin.esdtStorageHandler = storage
			case *esdtNFTMultiTransfer:
				builtin.esdtStorageHandler = storage
			default:
				t.Fatalf("unexpected builtin %T", builtin)
			}
			resolutions := 0
			resolve := func(_ *vmcommon.ContractCallInput, regulated bool) (vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, error) {
				require.True(t, regulated)
				resolutions++
				return nil, nil, nil
			}
			gate := &seamGate{regulated: true, check: func(string, []byte, *vmcommon.ParsedESDTTransfers, *vmcommon.ContractCallInput) error {
				t.Fatal("admission requires an available sender account")
				return nil
			}}

			output, parsed, err := invokeSeam(t, f.builtin, f.input, resolve, gate)
			require.ErrorIs(t, err, ErrNilUserAccount)
			require.Equal(t, 1, resolutions)
			require.Zero(t, reads)
			require.Zero(t, f.writes)
			require.Empty(t, f.trace)
			require.Nil(t, output)
			require.Nil(t, parsed)
		})
	}
}
