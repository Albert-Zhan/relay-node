// Package telegram provides a bounded JSON-only client for the official Bot API.
package telegram

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"time"
)

type API interface {
	Call(context.Context, string, any, any) error
}
type Client struct {
	Token string
	HTTP  *http.Client
}
type APIError struct {
	Code       int
	RetryAfter int
}

func (e *APIError) Error() string { return "Telegram API request failed" }
func ErrorCode(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		switch e.Code {
		case 400:
			return "telegram_bad_request"
		case 401:
			return "telegram_unauthorized"
		case 403:
			return "telegram_forbidden"
		case 429:
			return "telegram_rate_limited"
		}
	}
	return "telegram_unavailable"
}

var httpClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var methods = map[string]bool{"getMe": true, "getWebhookInfo": true, "setWebhook": true, "deleteWebhook": true, "setMyCommands": true, "getChat": true, "getChatMember": true, "sendMessage": true, "answerCallbackQuery": true, "leaveChat": true, "banChatMember": true, "unbanChatMember": true, "restrictChatMember": true, "deleteMessage": true, "approveChatJoinRequest": true, "declineChatJoinRequest": true, "pinChatMessage": true, "unpinChatMessage": true}

func (c *Client) Call(ctx context.Context, method string, input, output any) error {
	if !methods[method] {
		return errors.New("unsupported Telegram method")
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return errors.New("invalid Telegram payload")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+c.Token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = httpClient
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Telegram connection failed")
	}
	defer res.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return errors.New("Telegram response unavailable")
	}
	var result struct {
		OK         bool           `json:"ok"`
		ErrorCode  int            `json:"error_code"`
		Result     jsontext.Value `json:"result"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return errors.New("invalid Telegram response")
	}
	if !result.OK || res.StatusCode != 200 {
		return &APIError{Code: result.ErrorCode, RetryAfter: result.Parameters.RetryAfter}
	}
	if output != nil {
		if err = json.Unmarshal(result.Result, output); err != nil {
			return errors.New("invalid Telegram response data")
		}
	}
	return nil
}
