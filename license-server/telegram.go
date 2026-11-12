package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"
)

var telegramTokenPattern = regexp.MustCompile(`^[1-9][0-9]*:[A-Za-z0-9_-]+$`)

type telegramConfig struct {
	Token   string `json:"bot_token"`
	AdminID int64  `json:"admin_user_id"`
}

func readTelegramConfig(filename string) (telegramConfig, error) {
	var config struct {
		Telegram telegramConfig `json:"telegram"`
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return telegramConfig{}, fmt.Errorf("read bot config: %w", err)
	}
	if err := json.Unmarshal(data, &config, json.RejectUnknownMembers(true)); err != nil {
		// Configuration parsing errors may quote secret values.
		return telegramConfig{}, errors.New("invalid bot config: expected JSON with telegram.bot_token and telegram.admin_user_id")
	}
	if token := os.Getenv("RELAY_LICENSE_TELEGRAM_TOKEN"); token != "" {
		config.Telegram.Token = token
	}
	if config.Telegram.AdminID <= 0 || config.Telegram.AdminID >= 1<<52 {
		return telegramConfig{}, errors.New("set telegram.admin_user_id to your numeric Telegram user ID")
	}
	if len(config.Telegram.Token) > 256 || !telegramTokenPattern.MatchString(config.Telegram.Token) {
		return telegramConfig{}, errors.New("set telegram.bot_token or RELAY_LICENSE_TELEGRAM_TOKEN to a valid Telegram bot token")
	}
	return config.Telegram, nil
}

func runBot(args []string) error {
	flags := flag.NewFlagSet("bot", flag.ContinueOnError)
	filename := flags.String("config", "config.json", "Telegram JSON configuration file")
	if err := parse(flags, args); err != nil {
		return err
	}
	config, err := readTelegramConfig(*filename)
	if err != nil {
		return err
	}
	store, err := configuredLicenses(true)
	if err != nil {
		return err
	}
	defer store.close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	api := &telegramAPI{
		endpoint: "https://api.telegram.org/bot" + config.Token,
		client: &http.Client{
			Timeout: 40 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	bot := telegramBot{api: api, store: store, adminID: config.AdminID}
	if err := bot.run(ctx); ctx.Err() == nil {
		return err
	}
	return nil
}

type telegramBot struct {
	api     *telegramAPI
	store   *licenses
	adminID int64
	user    telegramUser
}

func (b *telegramBot) run(ctx context.Context) error {
	request, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := b.api.call(request, "getMe", struct{}{}, &b.user)
	cancel()
	if err != nil {
		return err
	}
	if !b.user.IsBot || b.user.ID <= 0 || b.user.Username == "" {
		return errors.New("Telegram getMe did not identify a bot account")
	}
	log.Print("Telegram license management bot started")

	var offset int64
	for ctx.Err() == nil {
		updates, err := b.api.getUpdates(ctx, offset)
		if err != nil {
			var apiErr *telegramAPIError
			if errors.As(err, &apiErr) && !apiErr.temporary() {
				return err
			}
			if ctx.Err() != nil {
				break
			}
			log.Print(err)
			delay := 5 * time.Second
			if apiErr != nil {
				delay = max(delay, apiErr.retryAfter)
			}
			waitTelegram(ctx, delay)
			continue
		}
		if len(updates) == 0 {
			// A successful poll acknowledged the preceding batch.
			offset = 0
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return nil
			}
			if update.ID < offset {
				continue
			}
			b.handleUpdate(ctx, update)
			offset = update.ID + 1
		}
	}
	return nil
}

func (b *telegramBot) handleUpdate(ctx context.Context, update telegramUpdate) {
	m := update.Message
	if m == nil || m.ID <= 0 || m.From == nil || m.From.IsBot || m.From.ID != b.adminID ||
		m.Chat.Type != "private" || m.Chat.ID != b.adminID || len(m.ForwardOrigin) != 0 || m.Text == "" {
		return
	}
	command, cancel := context.WithTimeout(ctx, 10*time.Second)
	reply := b.command(command, m)
	cancel()
	if reply == "" {
		return
	}
	if err := b.api.send(ctx, b.adminID, reply); err != nil && ctx.Err() == nil {
		log.Printf("Telegram reply delivery failed for message %d: %v", m.ID, err)
	}
}
