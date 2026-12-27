package quotes

import (
	"context"
	"errors"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

const AlgebraV19Directional = "algebra-v1.9-directional-fee@a45417ed"

var ErrAlgebraFeeState = errors.New("incomplete Algebra directional fee state")

func AlgebraV19ReferenceHash() common.Hash {
	return common.HexToHash("0x6c1bebd370ba84753516bc1393c0d0a6c645856da55f5393ac8ab3d6dbc861d3")
}

// AlgebraFeeWitness attests the pool and DataStorageOperator reads at the
// snapshot anchor. Timestamp is the block timestamp truncated to uint32.
type AlgebraFeeWitness struct {
	ChainID                             int64
	Deployment                          string
	Block                               common.Hash
	Generation                          uint64
	Pool, Operator, ActiveIncentive     common.Address
	Verified, Unlocked, LastInitialized bool
	Timestamp, LastTimestamp            uint32
	TimepointIndex                      uint16
	TickSpacing                         int
	FeeZto, FeeOtz                      uint16
	Update                              *AlgebraFeeUpdate
	// History contains pre-write slots and pool volume at Block, never
	// post-write endpoints. Verified on the enclosing witness binds its scope.
	History                      *AlgebraObservationHistory
	Sparse                       *dex.AlgebraSparseWitness
	PoolRuntime, OperatorRuntime common.Hash
}

type AlgebraObservationHistory struct {
	ChainID              int64
	Deployment           string
	Block                common.Hash
	Generation           uint64
	Pool, Operator       common.Address
	Verified             bool
	Ring                 dex.AlgebraRing
	VolumeInBlock        *big.Int
	ConfigZto, ConfigOtz dex.AlgebraV19FeeConfig
}

// AlgebraFeeUpdate is independent evidence of the exact post-write window
// endpoints. Its verifier must account for the ring, the virtual write and
// interpolation according to the pinned DataStorage implementation.
type AlgebraFeeUpdate struct {
	Block                          common.Hash
	Pool, Operator                 common.Address
	Verified                       bool
	Index                          uint16
	StartTimestamp, EndTimestamp   uint32
	StartIsOldest                  bool
	StartVolatility, EndVolatility *big.Int
	StartVolume, EndVolume         *big.Int
	ConfigZto, ConfigOtz           dex.AlgebraV19FeeConfig
}

type AlgebraResult struct {
	LocalResult
	AppliedFee, FeeZto, FeeOtz, TimepointIndex uint16
}

type LocalAlgebra struct {
	engine                *Local
	feeZto, feeOtz, index uint16
}

// NewProofBackedOfflineAlgebra authenticates the observation-side state before
// binding it to the existing canonical snapshot and offline quote interface.
func NewProofBackedOfflineAlgebra(state LocalState, w AlgebraFeeWitness, input dex.AlgebraSparseInput, trust dex.AlgebraIVTrust, proof dex.AlgebraIVProof) (*LocalAlgebra, error) {
	if w.History != nil || w.Update != nil || w.Sparse != nil || state.Pool.SqrtPriceX96 == nil ||
		state.Pool.SqrtPriceX96.Sign() <= 0 || state.Pool.SqrtPriceX96.BitLen() > 160 ||
		!common.IsHexAddress(state.Pool.Token0) || !common.IsHexAddress(state.Pool.Token1) ||
		common.HexToAddress(state.Pool.Token0) != trust.Token0 || common.HexToAddress(state.Pool.Token1) != trust.Token1 {
		return nil, ErrAlgebraFeeState
	}
	sparse, authenticated, err := dex.PrepareIndependentAlgebra(input, trust, proof)
	if err != nil {
		return nil, err
	}
	if authenticated.Price != common.BigToHash(state.Pool.SqrtPriceX96) || authenticated.TickSpacing != int32(w.TickSpacing) ||
		authenticated.FeeZto != w.FeeZto || authenticated.FeeOtz != w.FeeOtz {
		return nil, ErrAlgebraFeeState
	}
	w.Sparse = sparse
	return NewBoundedOfflineAlgebra(state, w)
}

// NewBoundedOfflineAlgebra supports the published V1.9 pool creation identity
// and independently attested directional fee state in an offline snapshot.
func NewBoundedOfflineAlgebra(state LocalState, w AlgebraFeeWitness) (*LocalAlgebra, error) {
	p := state.Pool
	if state.ProtocolVersion != AlgebraV19Directional || state.ReferenceHash != AlgebraV19ReferenceHash() ||
		p.DEX != pools.CamelotV3 || w.ActiveIncentive != (common.Address{}) {
		return nil, ErrLocalUnsupported
	}
	if !w.Verified || !w.Unlocked || !w.LastInitialized || w.ChainID != state.ChainID ||
		w.Deployment != state.Deployment || w.Block != state.Block || w.Generation != state.Generation ||
		w.Operator == (common.Address{}) || w.Pool != common.HexToAddress(p.Address) ||
		w.TickSpacing <= 0 || w.TickSpacing > 500 || p.TickState == nil || p.TickState.Spacing != 1 {
		return nil, ErrAlgebraFeeState
	}
	var zto, otz, index uint16
	var err error
	if w.Sparse != nil {
		if w.History != nil || w.Update != nil || p.CurrentTick == nil || p.Liquidity == nil ||
			p.Liquidity.Sign() < 0 || p.Liquidity.BitLen() > 128 {
			return nil, ErrAlgebraFeeState
		}
		anchor := dex.AlgebraSparseAnchor{ChainID: w.ChainID, Deployment: w.Deployment, Block: w.Block,
			Generation: w.Generation, Pool: w.Pool, Operator: w.Operator, PoolRuntime: w.PoolRuntime,
			OperatorRuntime: w.OperatorRuntime, Timestamp: w.Timestamp, Tick: *p.CurrentTick, Index: w.TimepointIndex}
		p.Liquidity.FillBytes(anchor.Liquidity[:])
		zto, otz, index, err = w.Sparse.Fees(anchor, w.LastTimestamp, w.FeeZto, w.FeeOtz)
		if err != nil {
			return nil, ErrAlgebraFeeState
		}
	} else if w.History != nil {
		h := w.History
		if !h.Verified || h.ChainID != w.ChainID || h.Deployment != w.Deployment ||
			h.Block != w.Block || h.Generation != w.Generation || h.Pool != w.Pool || h.Operator != w.Operator ||
			w.Update != nil || len(w.History.Ring.Points) == 0 ||
			w.History.Ring.Index != w.TimepointIndex || p.CurrentTick == nil || p.Liquidity == nil {
			return nil, ErrAlgebraFeeState
		}
		last := w.History.Ring.Points[len(w.History.Ring.Points)-1]
		if last.Timestamp != w.LastTimestamp {
			return nil, ErrAlgebraFeeState
		}
		result, replayErr := dex.AlgebraReplayObservation(w.History.Ring, w.Timestamp,
			*p.CurrentTick, p.Liquidity, w.History.VolumeInBlock)
		if replayErr != nil {
			return nil, ErrAlgebraFeeState
		}
		index, zto, otz = result.Ring.Index, w.FeeZto, w.FeeOtz
		if result.Written {
			for _, c := range []dex.AlgebraV19FeeConfig{w.History.ConfigZto, w.History.ConfigOtz} {
				if c.Gamma1 == 0 || c.Gamma2 == 0 || c.VolumeGamma == 0 {
					return nil, ErrAlgebraFeeState
				}
			}
			zto, err = dex.AlgebraV19Fee(result.VolatilityAverage, result.VolumeAverage, w.History.ConfigZto)
			if err == nil {
				otz, err = dex.AlgebraV19Fee(result.VolatilityAverage, result.VolumeAverage, w.History.ConfigOtz)
			}
		}
	} else {
		zto, otz, index, err = algebraFees(w)
	}
	if err != nil {
		return nil, err
	}
	state.Pool.Fee = uint32(zto)
	engine, err := newOfflinePool(state, true)
	if err != nil {
		return nil, err
	}
	engine.algebra, engine.reverseFee = true, otz
	return &LocalAlgebra{engine: engine, feeZto: zto, feeOtz: otz, index: index}, nil
}

func algebraFees(w AlgebraFeeWitness) (uint16, uint16, uint16, error) {
	if w.Timestamp == w.LastTimestamp {
		return w.FeeZto, w.FeeOtz, w.TimepointIndex, nil
	}
	u := w.Update
	if u == nil || !u.Verified || u.Block != w.Block || u.Pool != w.Pool || u.Operator != w.Operator ||
		u.Index != w.TimepointIndex+1 || u.EndTimestamp != w.Timestamp {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	duration := u.EndTimestamp - u.StartTimestamp
	if duration == 0 || duration > 86400 || duration < 86400 && !u.StartIsOldest {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	for _, c := range []dex.AlgebraV19FeeConfig{u.ConfigZto, u.ConfigOtz} {
		if c.Gamma1 == 0 || c.Gamma2 == 0 || c.VolumeGamma == 0 {
			return 0, 0, 0, ErrAlgebraFeeState
		}
	}
	volatility, ok := algebraCumulativeDelta(u.StartVolatility, u.EndVolatility, 88)
	if !ok {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	volume, ok := algebraCumulativeDelta(u.StartVolume, u.EndVolume, 144)
	if !ok {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	volatility.Quo(volatility, new(big.Int).SetUint64(uint64(duration)))
	volume.Rsh(volume, 57)
	zto, err := dex.AlgebraV19Fee(volatility, volume, u.ConfigZto)
	if err != nil {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	otz, err := dex.AlgebraV19Fee(volatility, volume, u.ConfigOtz)
	if err != nil {
		return 0, 0, 0, ErrAlgebraFeeState
	}
	return zto, otz, u.Index, nil
}

func algebraCumulativeDelta(start, end *big.Int, width int) (*big.Int, bool) {
	if start == nil || end == nil || start.Sign() < 0 || end.Sign() < 0 || start.BitLen() > width || end.BitLen() > width {
		return nil, false
	}
	result := new(big.Int).Sub(end, start)
	if result.Sign() < 0 {
		result.Add(result, new(big.Int).Lsh(big.NewInt(1), uint(width)))
	}
	return result, true
}

func (q LocalAlgebra) QuoteExactInput(ctx context.Context, req LocalRequest) (LocalResult, error) {
	r, err := q.QuoteDetailed(ctx, req)
	return r.LocalResult, err
}

func (q LocalAlgebra) QuoteDetailed(ctx context.Context, req LocalRequest) (AlgebraResult, error) {
	if err := ctx.Err(); err != nil {
		return AlgebraResult{}, err
	}
	if q.engine == nil {
		return AlgebraResult{}, ErrLocalUnsupported
	}
	r, err := q.engine.QuoteExactInput(ctx, req)
	if err != nil {
		return AlgebraResult{}, err
	}
	applied := q.feeOtz
	if strings.EqualFold(req.TokenIn, q.engine.pool.Token0) {
		applied = q.feeZto
	}
	return AlgebraResult{LocalResult: r, AppliedFee: applied, FeeZto: q.feeZto, FeeOtz: q.feeOtz, TimepointIndex: q.index}, nil
}
