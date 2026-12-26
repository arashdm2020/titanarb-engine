package market

import (
	"context"
	"math/big"
	"testing"

	"github.com/titanarb/titanarb-go/internal/cache"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func TestP05NewMutationSurvivesOlderAcknowledgement(t *testing.T) {
	const address = "0x0000000000000000000000000000000000000001"
	c := cache.NewPoolCache()
	c.Put(pools.Pool{Address: address, Liquidity: big.NewInt(10), LastUpdatedBlock: 100})
	caller := &syncFakeCaller{dirtyAddress: address}
	e := &Engine{cache: c, discoverer: pools.NewDiscoverer(caller, "", "", nil)}
	e.setLastStateBlock(100)
	e.advanceMarketStateSync(context.Background(), 105, DefaultSearchOptions())
	captured := make(chan struct{})
	resume := make(chan struct{})
	acknowledged := make(chan struct{})
	go func() {
		ticket := e.pendingDirtySnapshot()
		close(captured)
		<-resume
		e.ackPendingDirty(ticket, nil)
		close(acknowledged)
	}()
	<-captured
	e.advanceMarketStateSync(context.Background(), 110, DefaultSearchOptions())
	close(resume)
	<-acknowledged
	if _, ok := e.pendingDirtySnapshot()[address]; !ok {
		t.Fatal("acknowledging the older observation discarded the newer mutation")
	}
}
