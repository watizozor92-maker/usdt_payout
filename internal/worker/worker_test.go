package worker

import (
	"context"
	"errors"
	"testing"
	"time"
	"usdt_payout/internal/store"
	"usdt_payout/internal/tron"
)

type uncertainChain struct {
	MockChain
	sends int
}

func (c *uncertainChain) Broadcast(context.Context, string) error {
	c.sends++
	return errors.New("timeout")
}
func (c *uncertainChain) Confirm(context.Context, string, string, int64) (bool, error) {
	return false, errors.New("receipt unavailable")
}

func TestUncertainBroadcastNeedsReview(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := new(uncertainChain)
	w := Worker{Store: s, Chain: c, MaxAttempts: 1, ConfirmTimeout: time.Second}
	o := &store.Order{AppID: "app", MerchantOrderNo: "one", WithdrawNo: "w", Amount: "1"}
	if ok, err := s.Create(ctx, o, [3]int64{1e6, 1e6, 1e6}); err != nil || !ok {
		t.Fatal(err)
	}
	o, err = s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w.process(ctx, o)
	o, err = s.ByMerchant(ctx, "app", "one")
	if err != nil || o.Status != "review" || o.Result != "" || o.TxID == "" {
		t.Fatal("expected manual review", err)
	}
	w.process(ctx, o)
	if c.sends != 1 {
		t.Fatal("rebroadcast")
	}
	if _, err = s.ClaimCallback(ctx); !store.IsNotFound(err) {
		t.Fatal("unexpected callback")
	}
}

var _ Chain = (*tron.Client)(nil)
