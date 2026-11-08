package payments

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func signedRSA(t *testing.T, key *rsa.PrivateKey, raw string) string {
	t.Helper()
	h := sha256.Sum256([]byte(raw))
	b, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}
func TestAlipayRSA2AndResponseBinding(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	priv, _ := x509.MarshalPKCS8PrivateKey(key)
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	a, err := NewAlipay(config.Alipay{AppID: "app1", SellerID: "seller1", PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv})), PublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))})
	if err != nil {
		t.Fatal(err)
	}
	v := url.Values{"app_id": {"app1"}, "seller_id": {"seller1"}, "out_trade_no": {"order1"}, "trade_status": {"TRADE_SUCCESS"}, "sign_type": {"RSA2"}}
	v.Set("sign", signedRSA(t, key, alipayContent(v)))
	if n, err := a.Verify([]byte(v.Encode()), ""); err != nil || n != "order1" {
		t.Fatal(n, err)
	}
	for _, field := range []string{"seller_id", "app_id", "out_trade_no", "trade_status"} {
		bad := url.Values{}
		for k, x := range v {
			bad[k] = append([]string(nil), x...)
		}
		bad.Set(field, "forged")
		if _, err := a.Verify([]byte(bad.Encode()), ""); err == nil {
			t.Fatalf("accepted modified %s", field)
		}
	}
	v.Add("out_trade_no", "other")
	if _, err := a.Verify([]byte(v.Encode()), ""); err == nil {
		t.Fatal("duplicate key accepted")
	}
	payload := `{"code":"10000","trade_no":"trade1","out_trade_no":"order1","trade_status":"TRADE_SUCCESS","total_amount":"12.34"}`
	corrupt := false
	a.Client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://openapi.alipay.com/gateway.do" {
			t.Fatal(r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		signature := form.Get("sign")
		form.Del("sign")
		signContent := form.Encode()
		_ = signContent
		// A signature must include sign_type on outbound requests.
		parts := []string{}
		for _, k := range []string{"app_id", "biz_content", "charset", "format", "method", "sign_type", "timestamp", "version"} {
			parts = append(parts, k+"="+form.Get(k))
		}
		if verifyRSA(&key.PublicKey, []byte(strings.Join(parts, "&")), signature) != nil {
			t.Fatal("outbound RSA2 signature invalid")
		}
		envelope := `{"alipay_trade_query_response":` + payload + `,"sign":"` + signedRSA(t, key, payload) + `"}`
		if corrupt {
			envelope = strings.Replace(envelope, "12.34", "92.34", 1)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(envelope)), Header: http.Header{}}, nil
	})}
	r, err := a.Query(context.Background(), "order1")
	if err != nil || !r.Paid || r.Amount != 1234 {
		t.Fatal(r, err)
	}
	corrupt = true
	if _, err := a.Query(context.Background(), "order1"); err == nil {
		t.Fatal("unsigned amount modification accepted")
	}
}
func TestCryptomusOrderedPHPWebhookAndAuthentication(t *testing.T) {
	c := &Cryptomus{Config: config.Cryptomus{Merchant: "merchant1", Key: "test-payment-key"}}
	raw := `{"type":"payment","order_id":"order1","amount":"12.34","currency":"CNY","is_final":true,"status":"paid","additional_data":"中文/✓","nested":{"url":"https://example.com/a","n":3}}`
	canonical := strings.ReplaceAll(raw, "/", `\/`)
	signed := strings.TrimSuffix(raw, "}") + `,"sign":"` + cryptomusSign([]byte(canonical), c.Config.Key) + `"}`
	if n, err := c.Verify([]byte(signed), ""); err != nil || n != "order1" {
		t.Fatal(n, err)
	}
	for _, variant := range []string{strings.Replace(signed, "中文", `\u4e2d\u6587`, 1), strings.ReplaceAll(signed, "/", `\/`)} {
		if _, err := c.Verify([]byte(variant), ""); err != nil {
			t.Fatal("equivalent JSON escape rejected", err)
		}
	}
	pretty := strings.ReplaceAll(signed, ",", ", \n ")
	if _, err := c.Verify([]byte(pretty), ""); err != nil {
		t.Fatal("whitespace normalization", err)
	}
	if _, err := c.Verify([]byte(strings.Replace(signed, "12.34", "0.01", 1)), ""); err == nil {
		t.Fatal("tampered amount accepted")
	}
	if _, err := c.Verify([]byte(strings.TrimSuffix(signed, "}")+`,"status":"paid"}`), ""); err == nil {
		t.Fatal("duplicate key accepted")
	}
	c.Client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("merchant") != "merchant1" || r.Header.Get("sign") != cryptomusSign(b, c.Config.Key) {
			t.Fatal("bad merchant signature")
		}
		var input map[string]any
		json.Unmarshal(b, &input)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"state":0,"result":{"uuid":"id1","order_id":"order1","amount":"12.34000000","currency":"CNY","status":"wrong_amount","is_final":true}}`)), Header: http.Header{}}, nil
	})}
	r, err := c.Query(context.Background(), "order1")
	if err != nil || r.Paid || !r.Final || r.Amount != 1234 {
		t.Fatal(r, err)
	}
}
func TestDecimalPrecision(t *testing.T) {
	for _, s := range []string{"-1", "NaN", "1e3", "1.001", "10000000000.01", "1.", "1..2"} {
		if _, err := ParseAmount(s); err == nil {
			t.Fatal("accepted", s)
		}
	}
	for s, want := range map[string]int64{"0": 0, "0.0100": 1, "12.34": 1234, "10000000000.00": 1_000_000_000_000} {
		got, err := ParseAmount(s)
		if err != nil || got != want {
			t.Fatal(s, got, err)
		}
	}
}
