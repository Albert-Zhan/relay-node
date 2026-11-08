// Package payments implements the two merchant protocols. Redirects never prove payment.
package payments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

var ErrProvider = errors.New("支付网关暂时不可用，请稍后查单，勿重复付款")
var ErrSignature = errors.New("invalid payment signature")

type Invoice struct {
	Number                        string
	Amount                        int64
	Subject, NotifyURL, ReturnURL string
	ExpiresAt                     time.Time
}
type Result struct {
	Number, ID, Currency, Status, Checkout string
	Amount                                 int64
	Paid, Final                            bool
}
type Gateway interface {
	Create(context.Context, Invoice) (Result, error)
	Query(context.Context, string) (Result, error)
	Verify([]byte, string) (string, error)
}

func New(c config.Config) (map[string]Gateway, error) {
	gateways := map[string]Gateway{}
	if c.Alipay.AppID != "" {
		a, err := NewAlipay(c.Alipay)
		if err != nil {
			return nil, err
		}
		gateways["alipay"] = a
	}
	if c.Cryptomus.Merchant != "" {
		gateways["cryptomus"] = &Cryptomus{Config: c.Cryptomus}
	}
	return gateways, nil
}

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func request(ctx context.Context, httpClient *http.Client, url, contentType string, body []byte, headers map[string]string) ([]byte, error) {
	if httpClient == nil {
		httpClient = client
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, ErrProvider
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 || resp.StatusCode != 200 {
		return nil, ErrProvider
	}
	return raw, nil
}
func Decimal(n int64) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }

// ParseAmount accepts extra zero decimal places, never floating point rounding.
func ParseAmount(s string) (int64, error) {
	p := strings.Split(s, ".")
	if len(p) > 2 || len(p[0]) == 0 || len(p[0]) > 11 {
		return 0, ErrProvider
	}
	var whole int64
	for _, r := range p[0] {
		if r < '0' || r > '9' {
			return 0, ErrProvider
		}
		whole = whole*10 + int64(r-'0')
	}
	frac := ""
	if len(p) == 2 {
		frac = p[1]
		if frac == "" {
			return 0, ErrProvider
		}
	}
	for _, r := range frac {
		if r < '0' || r > '9' {
			return 0, ErrProvider
		}
	}
	if len(frac) > 2 {
		if strings.Trim(frac[2:], "0") != "" {
			return 0, ErrProvider
		}
		frac = frac[:2]
	}
	frac += "00"
	n := whole*100 + int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	if n > 1_000_000_000_000 {
		return 0, ErrProvider
	}
	return n, nil
}
