package replay

import (
	"bytes"
	"context"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/fees"
)

type NitroRouteFeeInput struct {
	From, Destination common.Address
	Calldata          []byte
	MultiplierBPS     uint64
	FeeCapWei         *big.Int
	SafetyBPS         uint64
}

// NitroRouteFeeAt reuses P01 with a captured exact-calldata NodeInterface
// response. The offline caller has no RPC or fallback. A missing measurement
// or different caller/calldata leaves the estimate unknown.
func (v View) NitroRouteFeeAt(ctx context.Context, at Anchor, input NitroRouteFeeInput) (fees.RouteFee, error) {
	if err := v.check(at); err != nil {
		return fees.RouteFee{}, err
	}
	destination, err := dex.AddressWord(input.Destination.Hex())
	if err != nil {
		return fees.RouteFee{}, err
	}
	call := capturedEthCaller{view: v}
	data := dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{destination, dex.BoolWord(false)}, input.Calldata)
	raw, err := call.EthCall(ctx, map[string]string{"from": input.From.Hex(), "to": fees.NodeInterface, "data": data})
	if err != nil {
		return fees.RouteFee{}, err
	}
	words, err := dex.DecodeWords(raw)
	if err != nil || len(words) != 4 {
		return fees.RouteFee{}, ErrInconsistent
	}
	units := dex.WordUint(words[0])
	if !units.IsUint64() {
		return fees.RouteFee{}, ErrInconsistent
	}
	svc := fees.New(call, "", "", input.SafetyBPS)
	fee, err := svc.EstimateRoute(ctx, input.From.Hex(), input.Destination.Hex(), input.Calldata,
		units.Uint64(), input.MultiplierBPS, input.FeeCapWei)
	if err != nil {
		return fees.RouteFee{}, err
	}
	fee.Timestamp = v.Now()
	return fee, nil
}

type capturedEthCaller struct{ view View }

func (c capturedEthCaller) EthCall(ctx context.Context, args map[string]string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	from, to := common.HexToAddress(args["from"]), common.HexToAddress(args["to"])
	data, err := hexutil.Decode(args["data"])
	if err != nil {
		return "", ErrUnsupported
	}
	for _, query := range c.view.stateCalls {
		if query.From == nil || *query.From != from || query.To != to || !bytes.Equal(query.Data, data) || query.Source == "" {
			continue
		}
		value, err := c.view.StateAt(c.view.block.Anchor, query.ID)
		if err != nil {
			return "", err
		}
		return hexutil.Encode(value), nil
	}
	return "", ErrUnsupported
}
