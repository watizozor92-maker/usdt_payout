package worker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

// PHP 侧业务失败回 HTTP 200 + 'fail' 正文，Go 必须视为失败重试而非已送达。
func TestCallbackRequiresSuccessBody(t *testing.T) {
	ctx := context.Background()
	o := &store.Order{AppID: "app", MerchantOrderNo: "one", WithdrawNo: "w", Amount: "1",
		NotifyURL: "", Result: "success"}
	w := Worker{Secret: "s", CallbackKey: "k", CallbackMax: 3}

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
		_, _ = rw.Write([]byte("fail"))
	}))
	o.NotifyURL = srv.URL
	w.CallbackURL = srv.URL
	w.HTTP = srv.Client()
	if err := w.callback(ctx, o); err == nil {
		t.Fatal("expected error on 'fail' body")
	}
	srv.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("success"))
	}))
	o.NotifyURL = srv2.URL
	w.CallbackURL = srv2.URL
	w.HTTP = srv2.Client()
	if err := w.callback(ctx, o); err != nil {
		t.Fatal("expected success on 'success' body", err)
	}
	srv2.Close()
}

var _ Chain = (*tron.Client)(nil)
