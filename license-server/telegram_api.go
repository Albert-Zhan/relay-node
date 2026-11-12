package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type telegramAPI struct {
	endpoint string
	client   *http.Client
}

type telegramUser struct {
	ID       int64  `json:"id"`
	IsBot    bool   `json:"is_bot"`
	Username string `json:"username"`
}

type telegramMessage struct {
	ID            int64          `json:"message_id"`
	From          *telegramUser  `json:"from"`
	ForwardOrigin jsontext.Value `json:"forward_origin"`
	Text          string         `json:"text"`
	Chat          struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
}

type telegramUpdate struct {
	ID      int64            `json:"update_id"`
	Message *telegramMessage `json:"message"`
}

type telegramAPIError struct {
	method     string
	status     int
	retryAfter time.Duration
}

func (e *telegramAPIError) Error() string {
	if e.status == 0 {
		return fmt.Sprintf("Telegram %s request failed", e.method)
	}
	return fmt.Sprintf("Telegram %s returned status %d", e.method, e.status)
}

func (e *telegramAPIError) temporary() bool {
	return e.status == 0 || e.status == http.StatusTooManyRequests || e.status >= 500
}

func (a *telegramAPI) call(ctx context.Context, method string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("encode Telegram %s request: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint+"/"+method, bytes.NewReader(body))
	if err != nil {
		return &telegramAPIError{method: method}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		// HTTP errors can include the request URL, which contains the bot token.
		return &telegramAPIError{method: method}
	}
	defer res.Body.Close()
	var payload struct {
		OK         bool           `json:"ok"`
		Result     jsontext.Value `json:"result"`
		ErrorCode  int            `json:"error_code"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.UnmarshalRead(io.LimitReader(res.Body, 4<<20), &payload)
	if res.StatusCode != http.StatusOK || decodeErr != nil || !payload.OK {
		status := res.StatusCode
		if status == http.StatusOK {
			status = 0
			if payload.ErrorCode >= 400 {
				status = payload.ErrorCode
			}
		}
		return &telegramAPIError{
			method: method, status: status,
			retryAfter: time.Duration(max(0, min(payload.Parameters.RetryAfter, 3600))) * time.Second,
		}
	}
	if output != nil && json.Unmarshal(payload.Result, output) != nil {
		return fmt.Errorf("invalid Telegram %s response", method)
	}
	return nil
}

func (a *telegramAPI) getUpdates(ctx context.Context, offset int64) ([]telegramUpdate, error) {
	var updates []telegramUpdate
	err := a.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": 25, "limit": 25, "allowed_updates": []string{"message"},
	}, &updates)
	return updates, err
}

func (a *telegramAPI) send(ctx context.Context, adminID int64, text string) error {
	input := map[string]any{
		"chat_id": adminID, "text": text,
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	for attempt := 1; ; attempt++ {
		request, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := a.call(request, "sendMessage", input, nil)
		cancel()
		var apiErr *telegramAPIError
		if attempt == 3 || !errors.As(err, &apiErr) || !apiErr.temporary() {
			return err
		}
		if !waitTelegram(ctx, max(time.Duration(attempt)*time.Second, apiErr.retryAfter)) {
			return ctx.Err()
		}
	}
}

func waitTelegram(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
