package payments

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

type Alipay struct {
	Config  config.Alipay
	private *rsa.PrivateKey
	public  *rsa.PublicKey
	Client  *http.Client
}

func keyBytes(s, kind string) []byte {
	if !strings.Contains(s, "-----BEGIN") {
		s = "-----BEGIN " + kind + "-----\n" + s + "\n-----END " + kind + "-----"
	}
	p, _ := pem.Decode([]byte(s))
	if p == nil {
		return nil
	}
	return p.Bytes
}
func NewAlipay(c config.Alipay) (*Alipay, error) {
	fail := errors.New("invalid Alipay RSA keys (use an RSA2 application private key and Alipay public key)")
	a := &Alipay{Config: c}
	b := keyBytes(c.PrivateKey, "PRIVATE KEY")
	if key, err := x509.ParsePKCS8PrivateKey(b); err == nil {
		a.private, _ = key.(*rsa.PrivateKey)
	} else {
		a.private, _ = x509.ParsePKCS1PrivateKey(b)
	}
	k, err := x509.ParsePKIXPublicKey(keyBytes(c.PublicKey, "PUBLIC KEY"))
	if err == nil {
		a.public, _ = k.(*rsa.PublicKey)
	}
	if a.private == nil || a.public == nil || a.private.N.BitLen() < 2048 || a.public.N.BitLen() < 2048 {
		return nil, fail
	}
	return a, nil
}
func alipayContent(v url.Values) string {
	keys := []string{}
	for k := range v {
		if k != "sign" && k != "sign_type" && v.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, k+"="+v.Get(k))
	}
	return strings.Join(parts, "&")
}
func verifyRSA(public *rsa.PublicKey, data []byte, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return ErrSignature
	}
	hash := sha256.Sum256(data)
	if rsa.VerifyPKCS1v15(public, crypto.SHA256, hash[:], sig) != nil {
		return ErrSignature
	}
	return nil
}
func (a *Alipay) call(ctx context.Context, method string, biz any, notify string) (jsontext.Value, error) {
	b, _ := json.Marshal(biz)
	v := url.Values{"app_id": {a.Config.AppID}, "method": {method}, "format": {"JSON"}, "charset": {"utf-8"}, "version": {"1.0"}, "timestamp": {time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")}, "biz_content": {string(b)}}
	if notify != "" {
		v.Set("notify_url", notify)
	}
	// Request signing includes sign_type; asynchronous callback verification excludes it.
	v.Set("sign_type", "RSA2")
	var data string
	keys := []string{}
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, k+"="+v.Get(k))
	}
	data = strings.Join(parts, "&")
	hash := sha256.Sum256([]byte(data))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.private, crypto.SHA256, hash[:])
	if err != nil {
		return nil, ErrProvider
	}
	v.Set("sign", base64.StdEncoding.EncodeToString(sig))
	raw, err := request(ctx, a.Client, "https://openapi.alipay.com/gateway.do", "application/x-www-form-urlencoded", []byte(v.Encode()), nil)
	if err != nil {
		return nil, err
	}
	var envelope map[string]jsontext.Value
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, ErrProvider
	}
	payload := envelope[strings.ReplaceAll(method, ".", "_")+"_response"]
	var signature string
	if json.Unmarshal(envelope["sign"], &signature) != nil || verifyRSA(a.public, payload, signature) != nil {
		return nil, ErrSignature
	}
	var status struct {
		Code    string `json:"code"`
		SubCode string `json:"sub_code"`
	}
	if json.Unmarshal(payload, &status) != nil {
		return nil, ErrProvider
	}
	if status.Code != "10000" {
		if method == "alipay.trade.query" && status.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return nil, nil
		}
		return nil, ErrProvider
	}
	return payload, nil
}
func (a *Alipay) Create(ctx context.Context, i Invoice) (Result, error) {
	raw, err := a.call(ctx, "alipay.trade.precreate", map[string]any{"out_trade_no": i.Number, "total_amount": Decimal(i.Amount), "subject": i.Subject, "timeout_express": "30m", "seller_id": a.Config.SellerID}, i.NotifyURL)
	if err != nil {
		return Result{}, err
	}
	var r struct {
		Number string `json:"out_trade_no"`
		QR     string `json:"qr_code"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Number != i.Number || !allowedCheckout(r.QR, "qr.alipay.com") {
		return Result{}, ErrProvider
	}
	return Result{Number: r.Number, Currency: "CNY", Amount: i.Amount, Status: "WAIT_BUYER_PAY", Checkout: r.QR}, nil
}
func (a *Alipay) Query(ctx context.Context, number string) (Result, error) {
	raw, err := a.call(ctx, "alipay.trade.query", map[string]string{"out_trade_no": number}, "")
	if err != nil {
		return Result{}, err
	}
	if raw == nil {
		return Result{Number: number, Status: "NOT_FOUND"}, nil
	}
	var r struct {
		Number   string `json:"out_trade_no"`
		ID       string `json:"trade_no"`
		Status   string `json:"trade_status"`
		Amount   string `json:"total_amount"`
		SellerID string `json:"seller_id"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Number != number || (r.SellerID != "" && r.SellerID != a.Config.SellerID) {
		return Result{}, ErrProvider
	}
	amount, err := ParseAmount(r.Amount)
	if err != nil {
		return Result{}, err
	}
	return Result{Number: r.Number, ID: r.ID, Currency: "CNY", Status: r.Status, Amount: amount, Paid: r.Status == "TRADE_SUCCESS" || r.Status == "TRADE_FINISHED", Final: r.Status == "TRADE_CLOSED" || r.Status == "TRADE_FINISHED"}, nil
}
func (a *Alipay) Verify(raw []byte, contentType string) (string, error) {
	v, err := url.ParseQuery(string(raw))
	if err != nil {
		return "", ErrSignature
	}
	for _, x := range v {
		if len(x) != 1 {
			return "", ErrSignature
		}
	}
	if v.Get("sign_type") != "RSA2" || v.Get("app_id") != a.Config.AppID || v.Get("seller_id") != a.Config.SellerID || verifyRSA(a.public, []byte(alipayContent(v)), v.Get("sign")) != nil {
		return "", ErrSignature
	}
	return v.Get("out_trade_no"), nil
}
func allowedCheckout(raw, host string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) < 2048 && u.Scheme == "https" && u.Host == host && u.User == nil && u.Fragment == ""
}
