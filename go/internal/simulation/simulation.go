// Package simulation performs the mandatory pre-broadcast eth_call,
// estimateGas, and authoritative Arbitrum post-estimation fee repricing.
package simulation

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"

	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type Caller interface {
	EthCall(context.Context, map[string]string) (string, error)
	EstimateGas(context.Context, rpc.CallMessage) (uint64, error)
}

type GasCaller interface {
	Caller
	GasPrice(context.Context) (*big.Int, error)
}

type Result struct {
	GasEstimate uint64
	Fee         fees.RouteFee
}

// Simulate executes both mandatory RPC simulations. It does not sign or send.
func Simulate(ctx context.Context, client GasCaller, feeService *fees.Service, from, to string, calldata []byte, multiplierBPS uint64) (Result, error) {
	if len(calldata) < 4 {
		return Result{}, fmt.Errorf("missing calldata")
	}
	call := rpc.CallMessage{From: from, To: to, Data: "0x" + hex.EncodeToString(calldata)}
	if _, err := client.EthCall(ctx, map[string]string{"from": call.From, "to": call.To, "data": call.Data}); err != nil {
		return Result{}, fmt.Errorf("eth_call: %w", err)
	}
	return estimate(ctx, client, feeService, call, calldata, multiplierBPS)
}

func Estimate(ctx context.Context, client GasCaller, feeService *fees.Service, from, to string, calldata []byte, multiplierBPS uint64) (fees.RouteFee, error) {
	call := rpc.CallMessage{From: from, To: to, Data: "0x" + hex.EncodeToString(calldata)}
	result, err := estimate(ctx, client, feeService, call, calldata, multiplierBPS)
	return result.Fee, err
}

func estimate(ctx context.Context, client GasCaller, feeService *fees.Service, call rpc.CallMessage, calldata []byte, multiplierBPS uint64) (Result, error) {
	if feeService == nil {
		return Result{}, fmt.Errorf("fee estimator unavailable")
	}
	gas, err := client.EstimateGas(ctx, call)
	if err != nil {
		return Result{}, fmt.Errorf("eth_estimateGas: %w", err)
	}
	cap, err := client.GasPrice(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("gas fee cap: %w", err)
	}
	fee, err := feeService.EstimateRoute(ctx, call.From, call.To, calldata, gas, multiplierBPS, cap)
	if err != nil {
		return Result{}, fmt.Errorf("Arbitrum fee repricing: %w", err)
	}
	return Result{GasEstimate: gas, Fee: fee}, nil
}
