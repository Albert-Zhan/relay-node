package payments

import (
	"bytes"
	"context"
	"crypto/md5" // Cryptomus specifies MD5 for its wire signature.
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

type Cryptomus struct {
	Config config.Cryptomus
	Client *http.Client
}

func cryptomusSign(raw []byte, key string) string {
	h := md5.Sum([]byte(base64.StdEncoding.EncodeToString(raw) + key))
	return hex.EncodeToString(h[:])
}
func (c *Cryptomus) call(ctx context.Context, path string, body any) (Result, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
	}
	raw, err = request(ctx, c.Client, "https://api.cryptomus.com/v1/"+path, "application/json", raw, map[string]string{"merchant": c.Config.Merchant, "sign": cryptomusSign(raw, c.Config.Key)})
	if err != nil {
		return Result{}, err
	}
	var envelope struct {
		State  int `json:"state"`
		Result struct {
			Number   string `json:"order_id"`
			ID       string `json:"uuid"`
			Currency string `json:"currency"`
			Amount   string `json:"amount"`
			Status   string `json:"status"`
			Checkout string `json:"url"`
			Final    bool   `json:"is_final"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.State != 0 {
		return Result{}, ErrProvider
	}
	r := envelope.Result
	n, err := ParseAmount(r.Amount)
	if err != nil || r.ID == "" || r.Number == "" {
		return Result{}, ErrProvider
	}
	// accuracy_payment_percent is zero. Only finalized paid statuses prove full
	// settlement; wrong_amount, locked and refunds always require operator review.
	return Result{Number: r.Number, ID: r.ID, Currency: r.Currency, Amount: n, Status: r.Status, Checkout: r.Checkout, Final: r.Final, Paid: r.Final && (r.Status == "paid" || r.Status == "paid_over")}, nil
}
func (c *Cryptomus) Create(ctx context.Context, i Invoice) (Result, error) {
	r, err := c.call(ctx, "payment", map[string]any{"amount": Decimal(i.Amount), "currency": "CNY", "order_id": i.Number, "url_callback": i.NotifyURL, "url_return": i.ReturnURL, "url_success": i.ReturnURL, "lifetime": 1800, "subtract": 0, "accuracy_payment_percent": 0, "is_payment_multiple": true, "additional_data": i.Number})
	if err != nil {
		return Result{}, err
	}
	if r.Number != i.Number || r.Amount != i.Amount || r.Currency != "CNY" || !allowedCheckout(r.Checkout, "pay.cryptomus.com") {
		return Result{}, ErrProvider
	}
	return r, nil
}
func (c *Cryptomus) Query(ctx context.Context, number string) (Result, error) {
	return c.call(ctx, "payment/info", map[string]string{"order_id": number})
}

// PHP JSON_UNESCAPED_UNICODE preserves object order, escapes slashes, and
// escapes U+2028/U+2029. Decode strings before re-encoding so input whitespace
// or equivalent string escapes cannot change the signing representation.
func phpValue(raw []byte) ([]byte, error) {
	d := jsontext.NewDecoder(bytes.NewReader(raw))
	var b bytes.Buffer
	e := jsontext.NewEncoder(&b, jsontext.EscapeForJS(true))
	for {
		t, err := d.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if err = e.WriteToken(t); err != nil {
			return nil, err
		}
	}
	return []byte(strings.ReplaceAll(strings.TrimSpace(b.String()), "/", `\/`)), nil
}
func (c *Cryptomus) Verify(raw []byte, contentType string) (string, error) {
	// A map would reorder keys and produce a different signature.
	d := jsontext.NewDecoder(bytes.NewReader(raw))
	t, err := d.ReadToken()
	if err != nil || t.Kind() != '{' {
		return "", ErrSignature
	}
	var b bytes.Buffer
	b.WriteByte('{')
	sign, number := "", ""
	first := true
	seen := map[string]bool{}
	for d.PeekKind() != '}' {
		key, err := d.ReadToken()
		if err != nil || key.Kind() != '"' {
			return "", ErrSignature
		}
		name := key.String()
		if seen[name] {
			return "", ErrSignature
		}
		seen[name] = true
		value, err := d.ReadValue()
		if err != nil {
			return "", ErrSignature
		}
		if name == "sign" {
			if json.Unmarshal(value, &sign) != nil {
				return "", ErrSignature
			}
			continue
		}
		if name == "order_id" {
			if json.Unmarshal(value, &number) != nil {
				return "", ErrSignature
			}
		}
		encoded, err := phpValue(value)
		if err != nil {
			return "", ErrSignature
		}
		k, _ := json.Marshal(name, jsontext.EscapeForJS(true))
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.Write(k)
		b.WriteByte(':')
		b.Write(encoded)
	}
	if _, err = d.ReadToken(); err != nil {
		return "", ErrSignature
	}
	if _, err = d.ReadToken(); err != io.EOF {
		return "", ErrSignature
	}
	b.WriteByte('}')
	if len(sign) != 32 || subtle.ConstantTimeCompare([]byte(cryptomusSign(b.Bytes(), c.Config.Key)), []byte(sign)) != 1 {
		return "", ErrSignature
	}
	return number, nil
}
