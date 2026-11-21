package builtInFunctions

import (
	"bytes"
	"fmt"
	"math/big"
	"sync"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-core-go/core/check"
	"github.com/multiversx/mx-chain-core-go/data/esdt"
	vmcommon "github.com/multiversx/mx-chain-vm-common-go"
)

type esdtNFTMultiTransfer struct {
	baseActiveHandler
	*baseComponentsHolder
	keyPrefix      []byte
	payableHandler vmcommon.PayableChecker
	funcGasCost    uint64
	accounts       vmcommon.AccountsAdapter
	gasConfig      vmcommon.BaseOperationCost
	mutExecution   sync.RWMutex
	rolesHandler   vmcommon.ESDTRoleHandler
	baseTokenID    []byte
}

const argumentsPerTransfer = uint64(3)

// NewESDTNFTMultiTransferFunc returns the esdt NFT multi transfer built-in function component
func NewESDTNFTMultiTransferFunc(
	funcGasCost uint64,
	marshaller vmcommon.Marshalizer,
	globalSettingsHandler vmcommon.GlobalMetadataHandler,
	accounts vmcommon.AccountsAdapter,
	shardCoordinator vmcommon.Coordinator,
	gasConfig vmcommon.BaseOperationCost,
	enableEpochsHandler vmcommon.EnableEpochsHandler,
	roleHandler vmcommon.ESDTRoleHandler,
	esdtStorageHandler vmcommon.ESDTNFTStorageHandler,
) (*esdtNFTMultiTransfer, error) {
	if check.IfNil(marshaller) {
		return nil, ErrNilMarshalizer
	}
	if check.IfNil(globalSettingsHandler) {
		return nil, ErrNilGlobalSettingsHandler
	}
	if check.IfNil(accounts) {
		return nil, ErrNilAccountsAdapter
	}
	if check.IfNil(shardCoordinator) {
		return nil, ErrNilShardCoordinator
	}
	if check.IfNil(enableEpochsHandler) {
		return nil, ErrNilEnableEpochsHandler
	}
	if check.IfNil(roleHandler) {
		return nil, ErrNilRolesHandler
	}
	if check.IfNil(esdtStorageHandler) {
		return nil, ErrNilESDTNFTStorageHandler
	}

	e := &esdtNFTMultiTransfer{
		keyPrefix:      []byte(baseESDTKeyPrefix),
		funcGasCost:    funcGasCost,
		accounts:       accounts,
		gasConfig:      gasConfig,
		mutExecution:   sync.RWMutex{},
		payableHandler: &disabledPayableHandler{},
		rolesHandler:   roleHandler,
		baseComponentsHolder: &baseComponentsHolder{
			esdtStorageHandler:    esdtStorageHandler,
			globalSettingsHandler: globalSettingsHandler,
			shardCoordinator:      shardCoordinator,
			enableEpochsHandler:   enableEpochsHandler,
			marshaller:            marshaller,
		},
		baseTokenID: []byte(vmcommon.EGLDIdentifier),
	}

	e.baseActiveHandler.activeHandler = func() bool {
		return e.enableEpochsHandler.IsFlagEnabled(ESDTNFTImprovementV1Flag)
	}

	return e, nil
}

// SetPayableChecker will set the payableCheck handler to the function
func (e *esdtNFTMultiTransfer) SetPayableChecker(payableHandler vmcommon.PayableChecker) error {
	if check.IfNil(payableHandler) {
		return ErrNilPayableHandler
	}

	e.payableHandler = payableHandler
	return nil
}

// SetNewGasConfig is called whenever gas cost is changed
func (e *esdtNFTMultiTransfer) SetNewGasConfig(gasCost *vmcommon.GasCost) {
	if gasCost == nil {
		return
	}

	e.mutExecution.Lock()
	e.funcGasCost = gasCost.BuiltInCost.ESDTNFTMultiTransfer
	e.gasConfig = gasCost.BaseOperationCost
	e.mutExecution.Unlock()
}

// ProcessBuiltinFunction resolves ESDT NFT transfer roles function call
// Requires the following arguments:
// arg0 - destination address
// arg1 - number of tokens to transfer
// list of (tokenID - nonce - quantity) - in case of ESDT nonce == 0
// function and list of arguments for SC Call
// if cross-shard, the rest of arguments will be filled inside the SCR
// arg0 - number of tokens to transfer
// list of (tokenID - nonce - quantity/ESDT NFT data)
// function and list of arguments for SC Call
func (e *esdtNFTMultiTransfer) ProcessBuiltinFunction(
	acntSnd, acntDst vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
) (*vmcommon.VMOutput, error) {
	return e.processBuiltinFunction(acntSnd, acntDst, vmInput, nil, nil)
}

// multiTransferArguments owns the native count and argument-prefix rules for both forms.
func (e *esdtNFTMultiTransfer) multiTransferArguments(args [][]byte, first int, fixTransferCount *bool) (uint64, uint64, error) {
	var enforceRange bool
	if fixTransferCount == nil {
		enforceRange = e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag)
	} else {
		enforceRange = *fixTransferCount
	}
	encodedCount := new(big.Int).SetBytes(args[first-1])
	count := encodedCount.Uint64()
	if enforceRange && (!encodedCount.IsUint64() || count > uint64(len(args))/argumentsPerTransfer) {
		return 0, 0, fmt.Errorf("%w, invalid number of transfers", ErrInvalidArguments)
	}
	if count == 0 {
		return 0, 0, fmt.Errorf("%w, 0 tokens to transfer", ErrInvalidArguments)
	}
	minimum := count*argumentsPerTransfer + uint64(first)
	if uint64(len(args)) < minimum {
		return 0, 0, fmt.Errorf("%w, invalid number of arguments", ErrInvalidArguments)
	}
	return count, minimum, nil
}

func (e *esdtNFTMultiTransfer) multiTransferIdentifiers(input *vmcommon.ContractCallInput, fixTransferCount *bool) ([][]byte, error) {
	if input == nil || len(input.Arguments) < 4 {
		return nil, nil
	}
	first := 1
	if bytes.Equal(input.CallerAddr, input.RecipientAddr) {
		first = 2
	}
	count, _, err := e.multiTransferArguments(input.Arguments, first, fixTransferCount)
	if err != nil {
		// Execution still owns the native validation and its error ordering.
		return nil, nil
	}
	if boundsErr := checkMultiTransferIdentifierBounds(count, len(input.Arguments)-first); boundsErr != nil {
		// Preserve the earlier native checks that do not require resolved
		// accounts. An incomplete vector cannot be classified or resolved.
		if err = checkBasicESDTArguments(input); err != nil {
			return nil, err
		}
		if first == 2 {
			if err = e.checkMultiTransferSenderDestination(input.CallerAddr, input.Arguments[0]); err != nil {
				return nil, err
			}
		} else if vmcommon.IsSystemAccountAddress(input.RecipientAddr) {
			return nil, ErrInvalidRcvAddr
		}
		return nil, boundsErr
	}

	identifiers := make([][]byte, int(count))
	for i := range identifiers {
		identifiers[i] = bytes.Clone(input.Arguments[first+i*int(argumentsPerTransfer)])
	}
	return identifiers, nil
}

// checkMultiTransferIdentifierBounds checks the available slots before the
// optional entry allocates or indexes the parsed count.
func checkMultiTransferIdentifierBounds(count uint64, availableArguments int) error {
	if count > uint64(availableArguments/int(argumentsPerTransfer)) {
		return fmt.Errorf("%w, invalid number of arguments", ErrInvalidArguments)
	}
	return nil
}

func (e *esdtNFTMultiTransfer) processBuiltinFunction(
	acntSnd, acntDst vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
	admission *esdtTransferAdmission,
	fixTransferCount *bool,
) (*vmcommon.VMOutput, error) {
	e.mutExecution.RLock()
	defer e.mutExecution.RUnlock()

	err := checkBasicESDTArguments(vmInput)
	if err != nil {
		return nil, err
	}
	if len(vmInput.Arguments) < 4 {
		return nil, ErrInvalidArguments
	}

	if bytes.Equal(vmInput.CallerAddr, vmInput.RecipientAddr) {
		return e.processESDTNFTMultiTransferOnSenderShard(acntSnd, vmInput, admission, fixTransferCount)
	}

	// in cross shard NFT transfer the sender account must be nil
	if !check.IfNil(acntSnd) {
		return nil, ErrInvalidRcvAddr
	}
	if check.IfNil(acntDst) || vmcommon.IsSystemAccountAddress(vmInput.RecipientAddr) {
		return nil, ErrInvalidRcvAddr
	}

	numOfTransfers, minNumOfArguments, shapeErr := e.multiTransferArguments(vmInput.Arguments, 1, fixTransferCount)
	if shapeErr != nil {
		return nil, shapeErr
	}

	vmOutput := &vmcommon.VMOutput{GasRemaining: vmInput.GasProvided}
	vmOutput.Logs = make([]*vmcommon.LogEntry, 0, numOfTransfers)
	startIndex := uint64(1)

	var prepared []*preparedESDTReceiverLeg
	if admission != nil {
		prepared = make([]*preparedESDTReceiverLeg, numOfTransfers)
		transfers := make([]*vmcommon.ESDTTransfer, numOfTransfers)
		for i := uint64(0); i < numOfTransfers; i++ {
			prepared[i], err = e.parseESDTReceiverLeg(vmInput, startIndex+i*argumentsPerTransfer, true)
			if err != nil {
				return nil, err
			}
			transfers[i] = prepared[i].transfer
		}
		if err = admission.check(vmInput, vmInput.RecipientAddr, int(minNumOfArguments), transfers, vmInput.CallerAddr); err != nil {
			return nil, err
		}
	}
	err = e.payableHandler.CheckPayable(vmInput, vmInput.RecipientAddr, int(minNumOfArguments))
	if err != nil {
		return nil, err
	}

	topicTokenData := make([]*TopicTokenData, 0)
	for i := uint64(0); i < numOfTransfers; i++ {
		tokenStartIndex := startIndex + i*argumentsPerTransfer
		leg := (*preparedESDTReceiverLeg)(nil)
		if prepared != nil {
			leg = prepared[i]
		} else {
			leg, err = e.parseESDTReceiverLeg(vmInput, tokenStartIndex, false)
			if err != nil {
				return nil, err
			}
		}
		tokenID, nonce, value := leg.transfer.ESDTTokenName, leg.transfer.ESDTTokenNonce, leg.transfer.ESDTValue
		esdtTokenKey := append(e.keyPrefix, tokenID...)
		if nonce > 0 {
			err = e.addNFTToDestination(vmInput.CallerAddr, vmInput.RecipientAddr, acntDst, leg.data, esdtTokenKey, nonce, vmInput.ReturnCallAfterError)
		} else if bytes.Equal(e.baseTokenID, tokenID) {
			// The account may consume its input. Retain the native event amount.
			err = acntDst.AddToBalance(new(big.Int).Set(value))
		} else {
			err = addToESDTBalance(acntDst, esdtTokenKey, value, e.marshaller, e.globalSettingsHandler, vmInput.ReturnCallAfterError)
		}
		if err != nil {
			return nil, fmt.Errorf("%w for token %s", err, string(tokenID))
		}

		if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
			topicTokenData = append(topicTokenData,
				&TopicTokenData{
					tokenID,
					nonce,
					value,
				})
		} else {
			addESDTEntryInVMOutput(vmOutput,
				[]byte(core.BuiltInFunctionMultiESDTNFTTransfer),
				tokenID,
				nonce,
				value,
				vmInput.CallerAddr,
				acntDst.AddressBytes())
		}
	}

	if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
		addESDTEntryForTransferInVMOutput(
			vmInput, vmOutput,
			[]byte(core.BuiltInFunctionMultiESDTNFTTransfer),
			acntDst.AddressBytes(),
			topicTokenData,
		)
	}

	// no need to consume gas on destination - sender already paid for it
	var isSCCallAfter bool
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) {
		isSCCallAfter = e.payableHandler.DetermineIsSCCallAfter(vmInput, vmInput.RecipientAddr, int(minNumOfArguments))
	} else {
		isSCCallAfter = len(vmInput.Arguments) > int(minNumOfArguments) && vmcommon.IsSmartContractAddress(vmInput.RecipientAddr)
	}
	if isSCCallAfter {
		var callArgs [][]byte
		if len(vmInput.Arguments) > int(minNumOfArguments)+1 {
			callArgs = vmInput.Arguments[minNumOfArguments+1:]
		}

		addOutputTransferToVMOutput(
			1,
			vmInput.CallerAddr,
			string(vmInput.Arguments[minNumOfArguments]),
			callArgs,
			vmInput.RecipientAddr,
			vmInput.GasLocked,
			vmInput.CallType,
			vmOutput)
	}

	return vmOutput, nil
}

func (e *esdtNFTMultiTransfer) processESDTNFTMultiTransferOnSenderShard(
	acntSnd vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
	admission *esdtTransferAdmission,
	fixTransferCount *bool,
) (*vmcommon.VMOutput, error) {
	dstAddress := vmInput.Arguments[0]
	if err := e.checkMultiTransferSenderDestination(vmInput.CallerAddr, dstAddress); err != nil {
		return nil, err
	}
	numOfTransfers, minNumOfArguments, shapeErr := e.multiTransferArguments(vmInput.Arguments, 2, fixTransferCount)
	if shapeErr != nil {
		return nil, shapeErr
	}

	skipGasUse := noGasUseIfReturnCallAfterErrorWithFlag(e.enableEpochsHandler, vmInput)
	multiTransferCost := numOfTransfers * e.funcGasCost
	if vmInput.GasProvided < multiTransferCost && !skipGasUse {
		return nil, ErrNotEnoughGas
	}

	var prepared []*vmcommon.ESDTTransfer
	if admission != nil {
		if check.IfNil(acntSnd) {
			return nil, ErrNilUserAccount
		}
		prepared = make([]*vmcommon.ESDTTransfer, numOfTransfers)
		for i := uint64(0); i < numOfTransfers; i++ {
			var parseErr error
			prepared[i], parseErr = e.parseESDTSenderLeg(vmInput, 2+i*argumentsPerTransfer,
				e.enableEpochsHandler.IsFlagEnabled(ConsistentTokensValuesLengthCheckFlag))
			if parseErr != nil {
				return nil, parseErr
			}
			leg := prepared[i]
			if bytes.Equal(leg.ESDTTokenName, e.baseTokenID) {
				if !e.enableEpochsHandler.IsFlagEnabled(EGLDInESDTMultiTransferFlag) {
					return nil, computeInsufficientQuantityESDTError(leg.ESDTTokenName, leg.ESDTTokenNonce)
				}
				if leg.ESDTTokenNonce != 0 || leg.ESDTTokenType != uint32(core.Fungible) {
					return nil, ErrInvalidNonce
				}
			} else {
				// Resolve only immutable type here. Mutable balances must still
				// be read sequentially by the unchanged native effect helper.
				data, readErr := e.esdtStorageHandler.GetESDTNFTTokenOnSender(acntSnd, append(e.keyPrefix, leg.ESDTTokenName...), leg.ESDTTokenNonce)
				if readErr != nil {
					return nil, readErr
				}
				leg.ESDTTokenType = data.Type
			}
		}
		if err := admission.check(vmInput, dstAddress, int(minNumOfArguments), prepared, acntSnd.AddressBytes()); err != nil {
			return nil, err
		}
	}
	acntDst, err := e.loadAccountIfInShard(dstAddress)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.payableHandler.CheckPayable(vmInput, dstAddress, int(minNumOfArguments))
		if err != nil {
			return nil, err
		}
	}

	vmOutput := &vmcommon.VMOutput{
		ReturnCode:   vmcommon.Ok,
		GasRemaining: computeGasRemainingIfNeeded(acntSnd, vmInput.GasProvided, multiTransferCost, skipGasUse),
		Logs:         make([]*vmcommon.LogEntry, 0, numOfTransfers),
	}

	startIndex := uint64(2)
	listEsdtData := make([]*esdt.ESDigitalToken, numOfTransfers)
	listTransferData := make([]*vmcommon.ESDTTransfer, numOfTransfers)
	if prepared != nil {
		listTransferData = prepared
	}

	isConsistentTokensValuesLenghtCheckEnabled := e.enableEpochsHandler.IsFlagEnabled(ConsistentTokensValuesLengthCheckFlag)
	topicTokenData := make([]*TopicTokenData, 0)
	for i := uint64(0); i < numOfTransfers; i++ {
		tokenStartIndex := startIndex + i*argumentsPerTransfer
		if admission == nil {
			listTransferData[i], err = e.parseESDTSenderLeg(vmInput, tokenStartIndex, isConsistentTokensValuesLenghtCheckEnabled)
			if err != nil {
				return nil, err
			}
		}

		listEsdtData[i], err = e.transferOneTokenOnSenderShard(
			acntSnd,
			acntDst,
			dstAddress,
			listTransferData[i],
			vmInput.ReturnCallAfterError)
		if core.IsGetNodeFromDBError(err) {
			return nil, err
		}
		if err != nil {
			return nil, fmt.Errorf("%w for token %s", err, string(listTransferData[i].ESDTTokenName))
		}

		if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
			topicTokenData = append(topicTokenData,
				&TopicTokenData{
					listTransferData[i].ESDTTokenName,
					listTransferData[i].ESDTTokenNonce,
					listTransferData[i].ESDTValue,
				})
		} else {
			addESDTEntryInVMOutput(vmOutput,
				[]byte(core.BuiltInFunctionMultiESDTNFTTransfer),
				listTransferData[i].ESDTTokenName,
				listTransferData[i].ESDTTokenNonce,
				listTransferData[i].ESDTValue,
				vmInput.CallerAddr,
				dstAddress)
		}
	}

	if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
		addESDTEntryForTransferInVMOutput(
			vmInput, vmOutput,
			[]byte(core.BuiltInFunctionMultiESDTNFTTransfer),
			dstAddress,
			topicTokenData,
		)
	}

	err = e.createESDTNFTOutputTransfers(vmInput, vmOutput, listEsdtData, listTransferData, dstAddress, skipGasUse)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.accounts.SaveAccount(acntDst)
		if err != nil {
			return nil, err
		}
	}

	return vmOutput, nil
}

func (e *esdtNFTMultiTransfer) checkMultiTransferSenderDestination(caller, destination []byte) error {
	if len(destination) != len(caller) {
		return fmt.Errorf("%w, not a valid destination address", ErrInvalidArguments)
	}
	if bytes.Equal(destination, caller) {
		return fmt.Errorf("%w, can not transfer to self", ErrInvalidArguments)
	}
	if e.shardCoordinator.ComputeId(destination) == core.MetachainShardId || vmcommon.IsSystemAccountAddress(destination) {
		return ErrInvalidRcvAddr
	}
	return nil
}

func (e *esdtNFTMultiTransfer) transferBaseToken(
	acntSnd vmcommon.UserAccountHandler,
	acntDst vmcommon.UserAccountHandler,
	transferData *vmcommon.ESDTTransfer,
) (*esdt.ESDigitalToken, error) {
	if !e.enableEpochsHandler.IsFlagEnabled(EGLDInESDTMultiTransferFlag) {
		// do not enable this flag on SovereignShards - there is no need for that, as base token is already an ESDT
		return nil, computeInsufficientQuantityESDTError(transferData.ESDTTokenName, transferData.ESDTTokenNonce)
	}

	if transferData.ESDTTokenNonce != 0 ||
		transferData.ESDTTokenType != uint32(core.Fungible) {
		return nil, ErrInvalidNonce
	}

	if !check.IfNil(acntSnd) {
		err := acntSnd.SubFromBalance(transferData.ESDTValue)
		if err != nil {
			return nil, err
		}
	}

	if !check.IfNil(acntDst) {
		err := acntDst.AddToBalance(transferData.ESDTValue)
		if err != nil {
			return nil, err
		}
	}

	baseESDTData := &esdt.ESDigitalToken{
		Type:  0,
		Value: big.NewInt(0).Set(transferData.ESDTValue),
	}
	return baseESDTData, nil
}

func (e *esdtNFTMultiTransfer) transferOneTokenOnSenderShard(
	acntSnd vmcommon.UserAccountHandler,
	acntDst vmcommon.UserAccountHandler,
	dstAddress []byte,
	transferData *vmcommon.ESDTTransfer,
	isReturnCallWithError bool,
) (*esdt.ESDigitalToken, error) {
	if transferData.ESDTValue.Cmp(zero) <= 0 {
		return nil, ErrInvalidNFTQuantity
	}

	if bytes.Equal(transferData.ESDTTokenName, e.baseTokenID) {
		return e.transferBaseToken(acntSnd, acntDst, transferData)
	}

	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && !vmcommon.ValidateToken(transferData.ESDTTokenName) {
		return nil, ErrInvalidTokenID
	}

	esdtTokenKey := append(e.keyPrefix, transferData.ESDTTokenName...)
	esdtData, err := e.esdtStorageHandler.GetESDTNFTTokenOnSender(acntSnd, esdtTokenKey, transferData.ESDTTokenNonce)
	if err != nil {
		return nil, err
	}
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && transferData.ESDTTokenNonce > 0 && esdtData.TokenMetaData == nil {
		return nil, ErrNFTDoesNotHaveMetadata
	}

	if esdtData.Value.Cmp(transferData.ESDTValue) < 0 {
		return nil, computeInsufficientQuantityESDTError(transferData.ESDTTokenName, transferData.ESDTTokenNonce)
	}
	esdtData.Value.Sub(esdtData.Value, transferData.ESDTValue)

	properties := vmcommon.NftSaveArgs{
		MustUpdateAllFields:         false,
		IsReturnWithError:           isReturnCallWithError,
		KeepMetaDataOnZeroLiquidity: false,
	}
	_, err = e.esdtStorageHandler.SaveESDTNFTToken(acntSnd.AddressBytes(), acntSnd, esdtTokenKey, transferData.ESDTTokenNonce, esdtData, properties)
	if err != nil {
		return nil, err
	}

	esdtData.Value.Set(transferData.ESDTValue)

	tokenID := esdtTokenKey
	if e.enableEpochsHandler.IsFlagEnabled(CheckCorrectTokenIDForTransferRoleFlag) {
		tokenID = transferData.ESDTTokenName
	}

	err = checkIfTransferCanHappenWithLimitedTransfer(tokenID, esdtTokenKey, acntSnd.AddressBytes(), dstAddress, e.globalSettingsHandler, e.rolesHandler, acntSnd, acntDst, isReturnCallWithError)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.addNFTToDestination(
			acntSnd.AddressBytes(),
			dstAddress,
			acntDst,
			esdtData,
			esdtTokenKey,
			transferData.ESDTTokenNonce,
			isReturnCallWithError,
		)
		if err != nil {
			return nil, err
		}
	} else {
		keepMetadataOnZeroLiquidity, err := shouldKeepMetaDataOnZeroLiquidity(acntSnd, transferData.ESDTTokenName, esdtData.Type, e.marshaller, e.enableEpochsHandler)
		if err != nil {
			return nil, err
		}

		err = e.esdtStorageHandler.AddToLiquiditySystemAcc(esdtTokenKey, esdtData.Type, transferData.ESDTTokenNonce, big.NewInt(0).Neg(transferData.ESDTValue), keepMetadataOnZeroLiquidity)
		if err != nil {
			return nil, err
		}
	}

	return esdtData, nil
}

func computeInsufficientQuantityESDTError(tokenID []byte, nonce uint64) error {
	err := fmt.Errorf("%w for token: %s", ErrInsufficientQuantityESDT, string(tokenID))
	if nonce > 0 {
		err = fmt.Errorf("%w nonce %d", err, nonce)
	}

	return err
}

func (e *esdtNFTMultiTransfer) loadAccountIfInShard(dstAddress []byte) (vmcommon.UserAccountHandler, error) {
	if e.shardCoordinator.SelfId() != e.shardCoordinator.ComputeId(dstAddress) {
		return nil, nil
	}

	accountHandler, errLoad := e.accounts.LoadAccount(dstAddress)
	if errLoad != nil {
		return nil, errLoad
	}
	userAccount, ok := accountHandler.(vmcommon.UserAccountHandler)
	if !ok {
		return nil, ErrWrongTypeAssertion
	}

	return userAccount, nil
}

func (e *esdtNFTMultiTransfer) createESDTNFTOutputTransfers(
	vmInput *vmcommon.ContractCallInput,
	vmOutput *vmcommon.VMOutput,
	listESDTData []*esdt.ESDigitalToken,
	listESDTTransfers []*vmcommon.ESDTTransfer,
	dstAddress []byte,
	skipGasUse bool,
) error {
	multiTransferCallArgs := make([][]byte, 0, argumentsPerTransfer*uint64(len(listESDTTransfers))+1)
	numTokenTransfer := big.NewInt(int64(len(listESDTTransfers))).Bytes()
	multiTransferCallArgs = append(multiTransferCallArgs, numTokenTransfer)

	for i, esdtTransfer := range listESDTTransfers {
		multiTransferCallArgs = append(multiTransferCallArgs, esdtTransfer.ESDTTokenName)
		nonceAsBytes := []byte{0}
		if esdtTransfer.ESDTTokenNonce > 0 {
			nonceAsBytes = big.NewInt(0).SetUint64(esdtTransfer.ESDTTokenNonce).Bytes()
		}
		multiTransferCallArgs = append(multiTransferCallArgs, nonceAsBytes)

		if esdtTransfer.ESDTTokenNonce > 0 {
			wasAlreadySent, err := e.esdtStorageHandler.WasAlreadySentToDestinationShardAndUpdateState(esdtTransfer.ESDTTokenName, esdtTransfer.ESDTTokenNonce, dstAddress)
			if err != nil {
				return err
			}

			sendCrossShardAsMarshalledData := !wasAlreadySent || esdtTransfer.ESDTValue.Cmp(oneValue) == 0 ||
				len(esdtTransfer.ESDTValue.Bytes()) > vmcommon.MaxLengthForValueToOptTransfer
			if sendCrossShardAsMarshalledData {
				marshaledNFTTransfer, err := e.marshaller.Marshal(listESDTData[i])
				if err != nil {
					return err
				}

				if !skipGasUse {
					gasForTransfer := uint64(len(marshaledNFTTransfer)) * e.gasConfig.DataCopyPerByte
					if gasForTransfer > vmOutput.GasRemaining {
						return ErrNotEnoughGas
					}
					vmOutput.GasRemaining -= gasForTransfer
				}

				multiTransferCallArgs = append(multiTransferCallArgs, marshaledNFTTransfer)
			} else {
				multiTransferCallArgs = append(multiTransferCallArgs, esdtTransfer.ESDTValue.Bytes())
			}

		} else {
			multiTransferCallArgs = append(multiTransferCallArgs, esdtTransfer.ESDTValue.Bytes())
		}
	}

	minNumOfArguments := uint64(len(listESDTTransfers))*argumentsPerTransfer + 2
	if uint64(len(vmInput.Arguments)) > minNumOfArguments {
		multiTransferCallArgs = append(multiTransferCallArgs, vmInput.Arguments[minNumOfArguments:]...)
	}

	isSCCallAfter := e.payableHandler.DetermineIsSCCallAfter(vmInput, dstAddress, int(minNumOfArguments))

	if e.shardCoordinator.SelfId() != e.shardCoordinator.ComputeId(dstAddress) {
		gasToTransfer := uint64(0)
		if isSCCallAfter {
			gasToTransfer = vmOutput.GasRemaining
			vmOutput.GasRemaining = 0
		}
		addNFTTransferToVMOutput(
			1,
			dstAddress,
			core.BuiltInFunctionMultiESDTNFTTransfer,
			multiTransferCallArgs,
			gasToTransfer,
			vmInput,
			vmOutput,
		)

		return nil
	}

	if isSCCallAfter {
		var callArgs [][]byte
		if uint64(len(vmInput.Arguments)) > minNumOfArguments+1 {
			callArgs = vmInput.Arguments[minNumOfArguments+1:]
		}

		addOutputTransferToVMOutput(
			1,
			vmInput.CallerAddr,
			string(vmInput.Arguments[minNumOfArguments]),
			callArgs,
			dstAddress,
			vmInput.GasLocked,
			vmInput.CallType,
			vmOutput)
	}

	return nil
}

// IsInterfaceNil returns true if underlying object in nil
func (e *esdtNFTMultiTransfer) IsInterfaceNil() bool {
	return e == nil
}

// parseESDTSenderLeg is the native sender tuple parse, shared by lazy ordinary
// execution and complete-vector gated preparation. It never reads a balance.
func (e *esdtNFTMultiTransfer) parseESDTSenderLeg(input *vmcommon.ContractCallInput, index uint64, checkLength bool) (*vmcommon.ESDTTransfer, error) {
	if len(input.Arguments[index+2]) > core.MaxLenForESDTIssueMint && checkLength {
		return nil, fmt.Errorf("%w: max length for a transfer value is %d", ErrInvalidArguments, core.MaxLenForESDTIssueMint)
	}
	transfer := &vmcommon.ESDTTransfer{
		ESDTValue:      big.NewInt(0).SetBytes(input.Arguments[index+2]),
		ESDTTokenName:  input.Arguments[index],
		ESDTTokenType:  0,
		ESDTTokenNonce: big.NewInt(0).SetBytes(input.Arguments[index+1]).Uint64(),
	}
	if transfer.ESDTTokenNonce > 0 {
		transfer.ESDTTokenType = uint32(core.NonFungible)
	}
	return transfer, nil
}

type preparedESDTReceiverLeg struct {
	transfer *vmcommon.ESDTTransfer
	data     *esdt.ESDigitalToken
}

// parseESDTReceiverLeg owns the receiver's native full/compact metadata rules.
// Its effective quantity is the decoded Value, not a second numeric parser.
func (e *esdtNFTMultiTransfer) parseESDTReceiverLeg(input *vmcommon.ContractCallInput, index uint64, requireMetadata bool) (*preparedESDTReceiverLeg, error) {
	tokenID := input.Arguments[index]
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && !bytes.Equal(e.baseTokenID, tokenID) && !vmcommon.ValidateToken(tokenID) {
		return nil, ErrInvalidTokenID
	}
	nonce := big.NewInt(0).SetBytes(input.Arguments[index+1]).Uint64()
	value := big.NewInt(0)
	var data *esdt.ESDigitalToken
	if nonce > 0 {
		data = &esdt.ESDigitalToken{Value: big.NewInt(0)}
		if len(input.Arguments[index+2]) > vmcommon.MaxLengthForValueToOptTransfer {
			if err := e.marshaller.Unmarshal(data, input.Arguments[index+2]); err != nil {
				return nil, fmt.Errorf("%w for token %s", err, string(tokenID))
			}
			if data.Value == nil {
				return nil, ErrNilValue
			}
		} else {
			data.Value = big.NewInt(0).SetBytes(input.Arguments[index+2])
			data.Type = uint32(core.NonFungible)
			if e.enableEpochsHandler.IsFlagEnabled(DynamicEsdtFlag) {
				err := loadESDTTransferMetadata(e.esdtStorageHandler, append(e.keyPrefix, tokenID...), nonce, data, requireMetadata)
				if err != nil {
					return nil, err
				}
			} else if requireMetadata {
				return nil, errUnavailableESDTTransferMetadata
			}
		}
		value.Set(data.Value)
	} else {
		value.SetBytes(input.Arguments[index+2])
	}
	typ := uint32(core.Fungible)
	if data != nil {
		typ = data.Type
	}
	return &preparedESDTReceiverLeg{transfer: &vmcommon.ESDTTransfer{ESDTTokenName: tokenID, ESDTTokenNonce: nonce, ESDTTokenType: typ, ESDTValue: value}, data: data}, nil
}
