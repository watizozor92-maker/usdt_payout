package store

import (
	"context"
	"errors"
	"testing"
)

func TestRollingLimitsAndDuplicate(t *testing.T) {
	s, e := Open(t.TempDir() + "/db")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := context.Background()
	put := func(id, amount string, l [3]int64) (bool, error) {
		return s.Create(ctx, &Order{WithdrawNo: id, MerchantOrderNo: id, Amount: amount}, l)
	}
	l := [3]int64{1e6, 1e6, 2e6}
	if _, e := put("a", "1.000001", l); !errors.Is(e, ErrLimit) {
		t.Fatal(e)
	}
	if ok, e := put("a", "1", l); !ok || e != nil {
		t.Fatal(e)
	}
	if ok, e := put("a", "1", l); ok || e != nil {
		t.Fatal(e)
	}
	if _, e := put("b", "0.000001", l); !errors.Is(e, ErrLimit) {
		t.Fatal(e)
	}
	l[1] = 3e6
	if ok, e := put("b", "1", l); !ok || e != nil {
		t.Fatal(e)
	}
	if _, e := put("c", "0.000001", l); !errors.Is(e, ErrLimit) {
		t.Fatal(e)
	}
}
