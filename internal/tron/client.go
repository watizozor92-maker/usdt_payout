package tron

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"io"
	"net/http"
	"strings"
	"time"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	secdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/mr-tron/base58"
	"golang.org/x/crypto/sha3"
)

type Client struct {
	baseURL, apiKey, contract, owner string
	key                              *secp.PrivateKey
	http                             *http.Client
	confirmations                    int
}
type Prepared struct{ TxID, SignedJSON string }

var ErrTransactionFailed = errors.New("on-chain transaction failed")

func New(baseURL, apiKey, privateHex, contract string, confirmations int) (*Client, error) {
	b, err := hex.DecodeString(privateHex)
	if err != nil || len(b) != 32 {
		return nil, errors.New("invalid TRON private key")
	}
	key := secp.PrivKeyFromBytes(b)
	if key.Key.IsZero() || !bytes.Equal(key.Serialize(), b) {
		return nil, errors.New("invalid signing key")
	}
	c := &Client{baseURL: baseURL, apiKey: apiKey, contract: contract, key: key, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, confirmations: confirmations}
	pub := key.PubKey().SerializeUncompressed()
	keccak := sha3.NewLegacyKeccak256()
	_, _ = keccak.Write(pub[1:])
	digest := keccak.Sum(nil)
	payload := append([]byte{0x41}, digest[12:]...)
	h1 := sha256.Sum256(payload)
	h2 := sha256.Sum256(h1[:])
	c.owner = base58.Encode(append(payload, h2[:4]...))
	return c, nil
}

func (c *Client) Prepare(ctx context.Context, to string, units int64) (Prepared, error) {
	toRaw, err := decodeAddress(to)
	if err != nil {
		return Prepared{}, err
	}
	toHex := hex.EncodeToString(toRaw[1:])
	parameter := strings.Repeat("0", 24) + toHex + fmt.Sprintf("%064x", units)
	req := map[string]any{"owner_address": c.owner, "contract_address": c.contract, "function_selector": "transfer(address,uint256)", "parameter": parameter, "fee_limit": 30_000_000, "call_value": 0, "visible": true}
	var resp struct {
		Result struct {
			Result  bool   `json:"result"`
			Message string `json:"message"`
		} `json:"result"`
		Transaction map[string]any `json:"transaction"`
	}
	if err := c.post(ctx, "/wallet/triggersmartcontract", req, &resp); err != nil {
		return Prepared{}, err
	}
	if !resp.Result.Result {
		return Prepared{}, fmt.Errorf("trigger contract rejected: %s", resp.Result.Message)
	}
	raw, _ := resp.Transaction["raw_data_hex"].(string)
	txid, _ := resp.Transaction["txID"].(string)
	rawBytes, err := hex.DecodeString(raw)
	if err != nil || raw == "" || txid == "" {
		return Prepared{}, errors.New("invalid transaction returned by TronGrid")
	}
	if err = c.validateTransfer(rawBytes, txid, parameter); err != nil {
		return Prepared{}, err
	}
	h := sha256.Sum256(rawBytes)
	compact := secdsa.SignCompact(c.key, h[:], false)
	recovery := compact[0] - 27
	sig := append(append([]byte{}, compact[1:]...), recovery)
	resp.Transaction["signature"] = []string{hex.EncodeToString(sig)}
	signed, err := json.Marshal(resp.Transaction)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{TxID: txid, SignedJSON: string(signed)}, nil
}

func (c *Client) Broadcast(ctx context.Context, signed string) error {
	var tx map[string]any
	if err := json.Unmarshal([]byte(signed), &tx); err != nil {
		return err
	}
	var resp struct {
		Result        bool `json:"result"`
		Code, Message string
	}
	if err := c.post(ctx, "/wallet/broadcasttransaction", tx, &resp); err != nil {
		return err
	}
	if !resp.Result && resp.Code != "DUP_TRANSACTION_ERROR" {
		return fmt.Errorf("broadcast rejected: %s %s", resp.Code, resp.Message)
	}
	return nil
}

func (c *Client) Confirm(ctx context.Context, txid, to string, units int64) (bool, error) {
	var info struct {
		ID  string `json:"id"`
		Log []struct {
			Address, Data string
			Topics        []string
		} `json:"log"`
		BlockNumber int64 `json:"blockNumber"`
		Receipt     struct {
			Result string `json:"result"`
		} `json:"receipt"`
		Result string `json:"result"`
	}
	if err := c.post(ctx, "/walletsolidity/gettransactioninfobyid", map[string]string{"value": txid}, &info); err != nil {
		return false, err
	}
	if info.BlockNumber == 0 {
		return false, nil
	}
	if info.ID != txid || info.Receipt.Result == "" {
		return false, errors.New("incomplete receipt")
	}
	if info.Receipt.Result != "SUCCESS" || (info.Result != "" && info.Result != "SUCCESS") {
		if info.Result != "FAILED" {
			return false, errors.New("inconsistent receipt")
		}
		return false, fmt.Errorf("%w: %s", ErrTransactionFailed, info.Receipt.Result)
	}
	owner, _ := decodeAddress(c.owner)
	contract, err := decodeAddress(c.contract)
	dest, e := decodeAddress(to)
	if err != nil || e != nil || len(owner) != 21 {
		return false, errors.New("invalid expected addresses")
	}
	matches := 0
	for _, l := range info.Log {
		if l.Address == hex.EncodeToString(contract[1:]) && len(l.Topics) == 3 && l.Topics[0] == "ddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef" && l.Topics[1] == fmt.Sprintf("%064x", owner[1:]) && l.Topics[2] == fmt.Sprintf("%064x", dest[1:]) && l.Data == fmt.Sprintf("%064x", units) {
			matches++
		}
	}
	if matches != 1 {
		return false, errors.New("expected USDT transfer event missing or ambiguous")
	}
	if c.confirmations <= 1 {
		return true, nil
	}
	var block struct {
		BlockHeader struct {
			RawData struct {
				Number int64 `json:"number"`
			} `json:"raw_data"`
		} `json:"block_header"`
	}
	if err := c.post(ctx, "/walletsolidity/getnowblock", map[string]string{}, &block); err != nil {
		return false, err
	}
	return block.BlockHeader.RawData.Number-info.BlockNumber+1 >= int64(c.confirmations), nil
}

// Rebuild the exact TRON Transaction.raw protobuf. Only the two reference
// block fields and bounded timestamps are taken from the remote node.
func (c *Client) validateTransfer(raw []byte, id, parameter string) error {
	bad := errors.New("unexpected TRON transaction")
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != id {
		return bad
	}
	owner, e := decodeAddress(c.owner)
	contract, f := decodeAddress(c.contract)
	data, g := hex.DecodeString("a9059cbb" + parameter)
	if e != nil || f != nil || g != nil {
		return bad
	}
	var ref, hash []byte
	var expiry, stamp uint64
	for b := raw; len(b) > 0; {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return bad
		}
		b = b[n:]
		switch typ {
		case protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return bad
			}
			if num == 1 {
				ref = v
			} else if num == 4 {
				hash = v
			}
			b = b[m:]
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return bad
			}
			if num == 8 {
				expiry = v
			} else if num == 14 {
				stamp = v
			}
			b = b[m:]
		default:
			return bad
		}
	}
	now := uint64(time.Now().UnixMilli())
	if len(ref) != 2 || len(hash) != 8 || stamp < now-60000 || stamp > now+30000 || expiry < now+10000 || expiry > now+120000 || expiry <= stamp {
		return bad
	}
	field := func(b []byte, n protowire.Number, v []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(b, n, protowire.BytesType), v)
	}
	number := func(b []byte, n protowire.Number, v uint64) []byte {
		return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), v)
	}
	trigger := field(field(field(nil, 1, owner), 2, contract), 4, data)
	payload := field(field(nil, 1, []byte("type.googleapis.com/protocol.TriggerSmartContract")), 2, trigger)
	call := field(number(nil, 1, 31), 2, payload)
	expected := field(field(nil, 1, ref), 4, hash)
	expected = field(number(expected, 8, expiry), 11, call)
	expected = number(number(expected, 14, stamp), 18, 30_000_000)
	if !bytes.Equal(expected, raw) {
		return bad
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("TRON-PRO-API-KEY", c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("TronGrid HTTP %d: %s", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode TronGrid response: %w", err)
	}
	return nil
}
