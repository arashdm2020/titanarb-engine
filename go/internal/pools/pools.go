// Package pools discovers real supported DEX pools using their native ABIs.
package pools

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type DEX string

const (
	UniswapV3 DEX = "uniswap_v3"
	CamelotV3 DEX = "camelot_v3"
)

type Pool struct {
	// DEX identifies the legacy protocol family. DeploymentID identifies the
	// configured instance independently of its brand or protocol.
	DeploymentID        string `json:",omitempty"`
	Protocol            string `json:",omitempty"`
	Factory             string `json:",omitempty"`
	MinLiquidityRaw     string `json:",omitempty"`
	MetadataBound       bool   `json:",omitempty"`
	ExecutionRestricted bool   `json:",omitempty"`
	Token0Decimals      uint8  `json:",omitempty"`
	Token1Decimals      uint8  `json:",omitempty"`
	Address             string
	Token0              string
	Token1              string
	DEX                 DEX
	Fee                 uint32 // Camelot Algebra fees are dynamic and represented as zero.
	Liquidity           *big.Int
	SqrtPriceX96        *big.Int
	LastUpdatedBlock    uint64
	LastChangedBlock    uint64
	LastVerifiedBlock   uint64
	VerifiedHash        common.Hash
	VerifiedAt          time.Time
	ChainID             int64
	TickState           *TickState
	CurrentTick         *int32
}

func (p Pool) ProtocolVersion() string {
	if p.Protocol != "" {
		return p.Protocol
	}
	switch p.DEX {
	case UniswapV3:
		return registry.UniswapV3
	case CamelotV3:
		return registry.AlgebraV19
	}
	return ""
}

func ProtocolFamily(protocol string) DEX {
	switch protocol {
	case registry.UniswapV3:
		return UniswapV3
	case registry.AlgebraV19:
		return CamelotV3
	}
	return ""
}

func (p Pool) Clone() Pool {
	if p.Liquidity != nil {
		p.Liquidity = new(big.Int).Set(p.Liquidity)
	}
	if p.SqrtPriceX96 != nil {
		p.SqrtPriceX96 = new(big.Int).Set(p.SqrtPriceX96)
	}
	p.TickState = p.TickState.clone()
	if p.CurrentTick != nil {
		tick := *p.CurrentTick
		p.CurrentTick = &tick
	}
	return p
}

// FreshnessBlock keeps the existing legacy age for discovery-only callers.
// Canonically managed pools must have explicit hash-pinned verification.
func (p Pool) FreshnessBlock() uint64 {
	if p.ChainID == 0 {
		return p.LastUpdatedBlock
	}
	if p.VerifiedHash == (common.Hash{}) || p.VerifiedAt.IsZero() {
		return 0
	}
	return p.LastVerifiedBlock
}

// Swap is the canonical subset of a supported V3/Algebra Swap event needed by
// pair intelligence. Amounts retain their signed int256 semantics.
type Swap struct {
	Pool         string
	Amount0      *big.Int
	Amount1      *big.Int
	SqrtPriceX96 *big.Int
	Liquidity    *big.Int
	Block        uint64
}

// Observer receives already-fetched pool and Swap state. Implementations must
// be non-blocking because this hook is on the market hot path.
type Observer interface {
	ObservePool(Pool)
	ObserveSwap(Swap)
}

func (p Pool) Supports(tokenIn, tokenOut string) bool {
	return (strings.EqualFold(tokenIn, p.Token0) && strings.EqualFold(tokenOut, p.Token1)) ||
		(strings.EqualFold(tokenIn, p.Token1) && strings.EqualFold(tokenOut, p.Token0))
}

type Caller interface {
	EthCall(ctx context.Context, call map[string]string) (string, error)
	BlockNumber(ctx context.Context) (uint64, error)
}

type historicalCaller interface {
	EthCallAt(context.Context, map[string]string, string) (string, error)
}

type logCaller interface {
	Call(context.Context, string, any, any) error
}

var ErrLogQueryUnsupported = errors.New("pool log query unsupported")

type Discoverer struct {
	caller                Caller
	uniswapFactory        string
	camelotFactory        string
	fees                  []uint32
	getLogsBlockChunkSize uint64
	observerMu            sync.RWMutex
	observer              Observer
}

func NewDiscoverer(caller Caller, uniswapFactory, camelotFactory string, fees []uint32) *Discoverer {
	return &Discoverer{caller: caller, uniswapFactory: uniswapFactory, camelotFactory: camelotFactory, fees: append([]uint32(nil), fees...), getLogsBlockChunkSize: getLogsBlockChunkSizeFromEnv()}
}

func (d *Discoverer) SetObserver(observer Observer) {
	d.observerMu.Lock()
	d.observer = observer
	d.observerMu.Unlock()
}

func (d *Discoverer) notifyPool(pool Pool) {
	d.observerMu.RLock()
	observer := d.observer
	d.observerMu.RUnlock()
	if observer != nil {
		observer.ObservePool(pool)
	}
}

func (d *Discoverer) notifySwap(swap Swap) {
	d.observerMu.RLock()
	observer := d.observer
	d.observerMu.RUnlock()
	if observer != nil {
		observer.ObserveSwap(swap)
	}
}

// DiscoverPair returns every liquid real Uniswap pool at the configured fee
// tiers plus the native Algebra/Camelot pool. No ABI is shared by assumption.
func (d *Discoverer) DiscoverPair(ctx context.Context, tokenA, tokenB string) ([]Pool, error) {
	block, err := d.caller.BlockNumber(ctx)
	if err != nil {
		return nil, err
	}
	return d.DiscoverPairAt(ctx, tokenA, tokenB, block)
}

// DiscoverPairAt gives every state read in one market cycle the same pinned
// block tag when the RPC caller supports historical eth_call.
func (d *Discoverer) DiscoverPairAt(ctx context.Context, tokenA, tokenB string, block uint64) ([]Pool, error) {
	var found []Pool
	for _, fee := range d.fees {
		pool, err := d.uniswapPool(ctx, tokenA, tokenB, fee, block)
		if err != nil {
			return nil, err
		}
		if pool != nil && pool.Liquidity.Sign() > 0 {
			found = append(found, *pool)
		}
	}
	pool, err := d.camelotPool(ctx, tokenA, tokenB, block)
	if err != nil {
		return nil, err
	}
	if pool != nil && pool.Liquidity.Sign() > 0 {
		found = append(found, *pool)
	}
	return found, nil
}

// DiscoveryFeeTiers returns a copy of the configured Uniswap fee tiers so a
// background reconciler can checkpoint work at one venue/fee unit at a time.
func (d *Discoverer) DiscoveryFeeTiers() []uint32 {
	return append([]uint32(nil), d.fees...)
}

// DiscoverUniswapFeeAt discovers one bounded Uniswap fee-tier unit.
func (d *Discoverer) DiscoverUniswapFeeAt(ctx context.Context, tokenA, tokenB string, fee uint32, block uint64) ([]Pool, error) {
	pool, err := d.uniswapPool(ctx, tokenA, tokenB, fee, block)
	if err != nil || pool == nil || pool.Liquidity.Sign() <= 0 {
		return nil, err
	}
	return []Pool{*pool}, nil
}

// DiscoverCamelotPairAt discovers one bounded Camelot/Algebra pair unit.
func (d *Discoverer) DiscoverCamelotPairAt(ctx context.Context, tokenA, tokenB string, block uint64) ([]Pool, error) {
	pool, err := d.camelotPool(ctx, tokenA, tokenB, block)
	if err != nil || pool == nil || pool.Liquidity.Sign() <= 0 {
		return nil, err
	}
	return []Pool{*pool}, nil
}

// RefreshPoolAt updates only mutable pool state. Factory, token and static fee
// reads are intentionally reused from the cache during incremental cycles.
func (d *Discoverer) RefreshPoolAt(ctx context.Context, pool Pool, block uint64) (Pool, error) {
	updated, err := readPoolCore(pool, false, func(signature string) (string, error) {
		return d.poolRefreshCall(ctx, pool, signature, block)
	})
	if err != nil {
		return Pool{}, err
	}
	updated.LastUpdatedBlock = block
	d.notifyPool(updated)
	return updated, nil
}

func readPoolCore(pool Pool, pinned bool, call func(string) (string, error)) (Pool, error) {
	liquidityRaw, err := call("liquidity()")
	if err != nil {
		return Pool{}, err
	}
	liquidityWords, err := dex.DecodeWords(liquidityRaw)
	if err != nil || len(liquidityWords) < 1 {
		return Pool{}, fmt.Errorf("pool liquidity response invalid")
	}
	stateMethod := "slot0()"
	if pool.DEX == CamelotV3 {
		stateMethod = "globalState()"
	} else if pool.DEX != UniswapV3 {
		return Pool{}, fmt.Errorf("unsupported pool DEX")
	}
	stateRaw, err := call(stateMethod)
	if err != nil {
		return Pool{}, err
	}
	stateWords, err := dex.DecodeWords(stateRaw)
	if err != nil || len(stateWords) < 1 {
		return Pool{}, fmt.Errorf("pool state response invalid")
	}
	updated := pool
	updated.Liquidity = dex.WordUint(liquidityWords[0])
	updated.SqrtPriceX96 = dex.WordUint(stateWords[0])
	if pinned {
		if len(stateWords) < 2 {
			return Pool{}, fmt.Errorf("pinned pool current tick unavailable")
		}
		tick := dex.WordInt(stateWords[1])
		if !tick.IsInt64() || tick.Int64() < MinStateTick || tick.Int64() > MaxStateTick {
			return Pool{}, fmt.Errorf("pool current tick out of range")
		}
		value := int32(tick.Int64())
		updated.CurrentTick = &value
	}
	return updated, nil
}

type PinnedCaller interface {
	EthCallPinned(context.Context, int64, common.Hash, map[string]string) (string, error)
}

// ReadPinnedCore reads the supported venue's liquidity and price fields.
// The first read also checks the immutable token and static fee metadata.
func ReadPinnedCore(ctx context.Context, c PinnedCaller, chainID int64, hash common.Hash, pool Pool, first bool) (Pool, error) {
	call := func(signature string) (string, error) {
		return c.EthCallPinned(ctx, chainID, hash, map[string]string{"to": pool.Address, "data": dex.StaticCall(signature)})
	}
	if first {
		if pool.DeploymentID != "" {
			if !pool.MetadataBound {
				return Pool{}, errors.New("missing token metadata binding")
			}
			for _, token := range []struct {
				address  string
				decimals uint8
			}{{pool.Token0, pool.Token0Decimals}, {pool.Token1, pool.Token1Decimals}} {
				raw, err := c.EthCallPinned(ctx, chainID, hash, map[string]string{"to": token.address, "data": dex.StaticCall("decimals()")})
				if err != nil {
					return Pool{}, err
				}
				words, err := dex.DecodeWords(raw)
				if err != nil || len(words) != 1 || dex.WordUint(words[0]).Cmp(new(big.Int).SetUint64(uint64(token.decimals))) != 0 {
					return Pool{}, errors.New("pinned token decimals mismatch")
				}
			}
			a, err := dex.AddressWord(pool.Token0)
			if err != nil {
				return Pool{}, err
			}
			b, err := dex.AddressWord(pool.Token1)
			if err != nil {
				return Pool{}, err
			}
			var data string
			switch pool.ProtocolVersion() {
			case registry.UniswapV3:
				data = dex.StaticCall("getPool(address,address,uint24)", a, b, dex.Uint64Word(uint64(pool.Fee)))
			case registry.AlgebraV19:
				data = dex.StaticCall("poolByPair(address,address)", a, b)
			default:
				return Pool{}, errors.New("unsupported pool protocol")
			}
			raw, err := c.EthCallPinned(ctx, chainID, hash, map[string]string{"to": pool.Factory, "data": data})
			if err != nil {
				return Pool{}, err
			}
			words, err := dex.DecodeWords(raw)
			if err != nil || len(words) != 1 || !strings.EqualFold(dex.WordAddress(words[0]), pool.Address) {
				return Pool{}, errors.New("pinned factory association mismatch")
			}
		}
		for _, token := range []struct{ signature, address string }{{"token0()", pool.Token0}, {"token1()", pool.Token1}} {
			raw, err := call(token.signature)
			if err != nil {
				return Pool{}, err
			}
			words, err := dex.DecodeWords(raw)
			if err != nil || len(words) != 1 || !strings.EqualFold(dex.WordAddress(words[0]), token.address) {
				return Pool{}, fmt.Errorf("pinned pool token identity mismatch")
			}
		}
		if pool.DEX == UniswapV3 {
			raw, err := call("fee()")
			if err != nil {
				return Pool{}, err
			}
			words, err := dex.DecodeWords(raw)
			if err != nil || len(words) != 1 || dex.WordUint(words[0]).Cmp(new(big.Int).SetUint64(uint64(pool.Fee))) != 0 {
				return Pool{}, fmt.Errorf("pinned pool fee mismatch")
			}
		}
	}
	return readPoolCore(pool, true, call)
}

func (d *Discoverer) poolRefreshCall(ctx context.Context, pool Pool, signature string, block uint64) (string, error) {
	data := dex.StaticCall(signature)
	ctx = rpc.WithRequestMetadataFields(ctx, map[string]string{
		"contract_address":  strings.ToLower(pool.Address),
		"pool_address":      strings.ToLower(pool.Address),
		"calldata_selector": selector(data),
		"pool_call":         signature,
		"dex":               string(pool.DEX),
		"token_pair":        strings.ToLower(pool.Token0) + "/" + strings.ToLower(pool.Token1),
		"token0":            strings.ToLower(pool.Token0),
		"token1":            strings.ToLower(pool.Token1),
	})
	raw, err := d.call(ctx, pool.Address, data, block)
	if err != nil {
		return "", fmt.Errorf("pool refresh %s %s %s/%s: %w", pool.DEX, signature, pool.Token0, pool.Token1, err)
	}
	return raw, nil
}

type LogQueryStats struct {
	ChunksAttempted uint64
	ChunksSucceeded uint64
	ChunksFailed    uint64
	BlocksScanned   uint64
}

const (
	defaultGetLogsBlockChunkSize = uint64(5)
	maxGetLogsBlockChunkSize     = uint64(10_000)
)

func getLogsBlockChunkSizeFromEnv() uint64 {
	raw := strings.TrimSpace(os.Getenv("TITANARB_GETLOGS_BLOCK_CHUNK_SIZE"))
	if raw == "" {
		return defaultGetLogsBlockChunkSize
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed < 1 {
		return defaultGetLogsBlockChunkSize
	}
	if parsed > maxGetLogsBlockChunkSize {
		return maxGetLogsBlockChunkSize
	}
	return parsed
}

func (d *Discoverer) getLogsChunkSize() uint64 {
	if d == nil || d.getLogsBlockChunkSize == 0 {
		return defaultGetLogsBlockChunkSize
	}
	return d.getLogsBlockChunkSize
}

func (d *Discoverer) GetLogsChunkSize() uint64 {
	return d.getLogsChunkSize()
}

// ChangedPoolAddressesAt obtains the dirty pool set for an inclusive block
// range with bounded eth_getLogs requests. Any event from a supported pool marks
// the pool dirty; this conservatively includes swaps and in/out-of-range
// liquidity changes without assuming identical Uniswap and Algebra event ABIs.
func (d *Discoverer) ChangedPoolAddressesAt(ctx context.Context, poolAddresses []string, fromBlock, toBlock uint64) (map[string]struct{}, error) {
	changed, _, err := d.ChangedPoolAddressesAtWithStats(ctx, poolAddresses, fromBlock, toBlock)
	return changed, err
}

func (d *Discoverer) ChangedPoolAddressesAtWithStats(ctx context.Context, poolAddresses []string, fromBlock, toBlock uint64) (map[string]struct{}, LogQueryStats, error) {
	changed := make(map[string]struct{})
	var stats LogQueryStats
	if len(poolAddresses) == 0 || toBlock == 0 {
		return changed, stats, nil
	}
	caller, ok := d.caller.(logCaller)
	if !ok {
		return nil, stats, ErrLogQueryUnsupported
	}
	if fromBlock == 0 || fromBlock > toBlock {
		fromBlock = toBlock
	}
	chunkSize := d.getLogsChunkSize()
	totalBlocks := toBlock - fromBlock + 1
	chunkTotal := (totalBlocks + chunkSize - 1) / chunkSize
	addresses := append([]string(nil), poolAddresses...)
	for chunkStart, chunkIndex := fromBlock, uint64(1); chunkStart <= toBlock; chunkIndex++ {
		if err := ctx.Err(); err != nil {
			return changed, stats, err
		}
		chunkEnd := chunkStart + chunkSize - 1
		if chunkEnd < chunkStart || chunkEnd > toBlock {
			chunkEnd = toBlock
		}
		blockCount := chunkEnd - chunkStart + 1
		stats.ChunksAttempted++
		stats.BlocksScanned += blockCount
		var logs []struct {
			Address     string   `json:"address"`
			Data        string   `json:"data"`
			Topics      []string `json:"topics"`
			BlockNumber string   `json:"blockNumber"`
		}
		filter := map[string]any{
			"fromBlock": fmt.Sprintf("0x%x", chunkStart),
			"toBlock":   fmt.Sprintf("0x%x", chunkEnd),
			"address":   addresses,
		}
		batchCtx := rpc.WithRequestMetadataFields(ctx, map[string]string{
			"method":        "eth_getLogs",
			"from_block":    strconv.FormatUint(chunkStart, 10),
			"to_block":      strconv.FormatUint(chunkEnd, 10),
			"block_count":   strconv.FormatUint(blockCount, 10),
			"address_count": strconv.Itoa(len(addresses)),
			"chunk_index":   strconv.FormatUint(chunkIndex, 10),
			"chunk_total":   strconv.FormatUint(chunkTotal, 10),
		})
		err := caller.Call(batchCtx, "eth_getLogs", []any{filter}, &logs)
		if err != nil {
			stats.ChunksFailed++
			return changed, stats, err
		}
		stats.ChunksSucceeded++
		for _, entry := range logs {
			if entry.Address != "" {
				changed[strings.ToLower(entry.Address)] = struct{}{}
			}
			if swap, ok := decodeSwapLog(entry.Address, entry.Data, entry.Topics, entry.BlockNumber); ok {
				d.notifySwap(swap)
			}
		}
		if chunkEnd == toBlock {
			break
		}
		chunkStart = chunkEnd + 1
	}
	return changed, stats, nil
}

func (d *Discoverer) uniswapPool(ctx context.Context, a, b string, fee uint32, block uint64) (*Pool, error) {
	aw, err := dex.AddressWord(a)
	if err != nil {
		return nil, err
	}
	bw, err := dex.AddressWord(b)
	if err != nil {
		return nil, err
	}
	raw, err := d.call(ctx, d.uniswapFactory, dex.StaticCall("getPool(address,address,uint24)", aw, bw, dex.Uint64Word(uint64(fee))), block)
	if err != nil {
		return nil, err
	}
	words, err := dex.DecodeWords(raw)
	if err != nil {
		return nil, err
	}
	address := dex.WordAddress(words[0])
	if isZeroAddress(address) {
		return nil, nil
	}
	token0, token1, liquidity, err := d.corePoolState(ctx, address, block)
	if err != nil {
		return nil, err
	}
	feeRaw, err := d.call(ctx, address, dex.StaticCall("fee()"), block)
	if err != nil {
		return nil, err
	}
	feeWords, err := dex.DecodeWords(feeRaw)
	if err != nil {
		return nil, err
	}
	slot0Raw, err := d.call(ctx, address, dex.StaticCall("slot0()"), block)
	if err != nil {
		return nil, err
	}
	slotWords, err := dex.DecodeWords(slot0Raw)
	if err != nil {
		return nil, err
	}
	pool := &Pool{Address: address, Token0: token0, Token1: token1, DEX: UniswapV3, Fee: uint32(dex.WordUint(feeWords[0]).Uint64()), Liquidity: liquidity, SqrtPriceX96: dex.WordUint(slotWords[0]), LastUpdatedBlock: block}
	d.notifyPool(*pool)
	return pool, nil
}

func (d *Discoverer) camelotPool(ctx context.Context, a, b string, block uint64) (*Pool, error) {
	aw, err := dex.AddressWord(a)
	if err != nil {
		return nil, err
	}
	bw, err := dex.AddressWord(b)
	if err != nil {
		return nil, err
	}
	raw, err := d.call(ctx, d.camelotFactory, dex.StaticCall("poolByPair(address,address)", aw, bw), block)
	if err != nil {
		return nil, err
	}
	words, err := dex.DecodeWords(raw)
	if err != nil {
		return nil, err
	}
	address := dex.WordAddress(words[0])
	if isZeroAddress(address) {
		return nil, nil
	}
	token0, token1, liquidity, err := d.corePoolState(ctx, address, block)
	if err != nil {
		return nil, err
	}
	// Algebra's globalState is intentionally not decoded as Uniswap slot0. The
	// first word is captured only as a read-only state marker.
	stateRaw, err := d.call(ctx, address, dex.StaticCall("globalState()"), block)
	if err != nil {
		return nil, err
	}
	stateWords, err := dex.DecodeWords(stateRaw)
	if err != nil {
		return nil, err
	}
	pool := &Pool{Address: address, Token0: token0, Token1: token1, DEX: CamelotV3, Liquidity: liquidity, SqrtPriceX96: dex.WordUint(stateWords[0]), LastUpdatedBlock: block}
	d.notifyPool(*pool)
	return pool, nil
}

func (d *Discoverer) corePoolState(ctx context.Context, address string, block uint64) (string, string, *big.Int, error) {
	t0, err := d.call(ctx, address, dex.StaticCall("token0()"), block)
	if err != nil {
		return "", "", nil, err
	}
	t1, err := d.call(ctx, address, dex.StaticCall("token1()"), block)
	if err != nil {
		return "", "", nil, err
	}
	liq, err := d.call(ctx, address, dex.StaticCall("liquidity()"), block)
	if err != nil {
		return "", "", nil, err
	}
	w0, err := dex.DecodeWords(t0)
	if err != nil {
		return "", "", nil, err
	}
	w1, err := dex.DecodeWords(t1)
	if err != nil {
		return "", "", nil, err
	}
	wl, err := dex.DecodeWords(liq)
	if err != nil {
		return "", "", nil, err
	}
	return dex.WordAddress(w0[0]), dex.WordAddress(w1[0]), dex.WordUint(wl[0]), nil
}

func (d *Discoverer) call(ctx context.Context, to, data string, block uint64) (string, error) {
	if to == "" {
		return "", fmt.Errorf("protocol address missing")
	}
	if historical, ok := d.caller.(historicalCaller); ok && block > 0 {
		return historical.EthCallAt(ctx, map[string]string{"to": to, "data": data}, fmt.Sprintf("0x%x", block))
	}
	return d.caller.EthCall(ctx, map[string]string{"to": to, "data": data})
}

func selector(data string) string {
	if len(data) >= 10 {
		return strings.ToLower(data[:10])
	}
	return strings.ToLower(data)
}

func isZeroAddress(address string) bool {
	return strings.EqualFold(address, "0x0000000000000000000000000000000000000000")
}

var swapTopic = strings.ToLower(dex.EventTopic("Swap(address,address,int256,int256,uint160,uint128,int24)"))

func decodeSwapLog(address, data string, topics []string, blockHex string) (Swap, bool) {
	if len(topics) == 0 || !strings.EqualFold(topics[0], swapTopic) {
		return Swap{}, false
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(data, "0x"))
	if err != nil || len(raw) < 32*4 {
		return Swap{}, false
	}
	block := uint64(0)
	if strings.HasPrefix(blockHex, "0x") {
		_, _ = fmt.Sscanf(blockHex, "0x%x", &block)
	}
	return Swap{
		Pool: address, Amount0: signedWord(raw[0:32]), Amount1: signedWord(raw[32:64]),
		SqrtPriceX96: new(big.Int).SetBytes(raw[64:96]), Liquidity: new(big.Int).SetBytes(raw[96:128]), Block: block,
	}, true
}

func signedWord(raw []byte) *big.Int {
	value := new(big.Int).SetBytes(raw)
	if len(raw) == 32 && raw[0]&0x80 != 0 {
		value.Sub(value, new(big.Int).Lsh(big.NewInt(1), 256))
	}
	return value
}
