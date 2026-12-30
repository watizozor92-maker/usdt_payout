package tron

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestTransactionMatchesOrder(t *testing.T) {
	const addr = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	c := &Client{owner: addr, contract: addr}
	a, _ := decodeAddress(addr)
	param := fmt.Sprintf("%064x%064x", a[1:], 10)
	raw, _ := hex.DecodeString("0a0201022208000000000000000040")
	now := uint64(time.Now().UnixMilli())
	raw = protowire.AppendVarint(raw, now+60000)
	typ := "type.googleapis.com/protocol.TriggerSmartContract"
	body, err := hex.DecodeString(fmt.Sprintf("5aae01081f12a9010a31%x12740a15%x1215%x2244a9059cbb%s70", typ, a, a, param))
	if err != nil {
		t.Fatal(err)
	}
	raw = protowire.AppendVarint(append(raw, body...), now)
	raw = protowire.AppendVarint(append(raw, 0x90, 1), 30000000)
	id := fmt.Sprintf("%x", sha256.Sum256(raw))
	if err := c.validateTransfer(raw, id, param); err != nil {
		t.Fatal(err)
	}
	if c.validateTransfer(raw, id, strings.Repeat("0", 128)) == nil || c.validateTransfer(raw, "bad", param) == nil {
		t.Fatal("mismatch accepted")
	}
}

func TestReceiptNeedsTransfer(t *testing.T) {
	const addr = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	a, _ := decodeAddress(addr)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":"tx","blockNumber":1,"receipt":{"result":"SUCCESS"},"log":[{"address":"%x","data":"%064x","topics":["ddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef","%064x","%064x"]}]}`, a[1:], 10, a[1:], a[1:])
	}))
	defer s.Close()
	c := &Client{http: s.Client(), baseURL: s.URL, owner: addr, contract: addr, confirmations: 1}
	if ok, err := c.Confirm(context.Background(), "tx", addr, 10); !ok || err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Confirm(context.Background(), "tx", addr, 11); ok || err == nil {
		t.Fatal("amount mismatch accepted")
	}
}
