package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
)

const (
	issueUsage  = "/issue 面板IP[,面板IP] 到期时间 客户邮箱 [备注]"
	findUsage   = "/find 授权ID 或 /find 客户邮箱"
	renewUsage  = "/renew 授权ID 新到期时间"
	revokeUsage = "/revoke 授权ID"
	expiryHint  = "请填写将来的 RFC 3339 时间，例如 2027-12-31T23:59:59+08:00。"
	botHelp     = "RelayNode 授权管理\n\n" + issueUsage + "\n" + findUsage + "\n" +
		renewUsage + "\n" + revokeUsage + "\n\n" + expiryHint
)

func (b *telegramBot) command(ctx context.Context, m *telegramMessage) string {
	args := strings.Fields(m.Text)
	if len(args) == 0 || !strings.HasPrefix(args[0], "/") {
		return ""
	}
	command, username, addressed := strings.Cut(args[0], "@")
	if addressed && !strings.EqualFold(username, b.user.Username) {
		return ""
	}
	args = args[1:]
	switch command {
	case "/start", "/help":
		return botHelp
	case "/issue":
		return b.issue(ctx, m.ID, args)
	case "/find":
		return b.find(ctx, args)
	case "/renew":
		return b.renew(ctx, args)
	case "/revoke":
		if len(args) != 1 || !validNonce(args[0]) {
			return revokeUsage
		}
		if err := b.store.update(ctx, args[0], time.Time{}, true); err != nil {
			return telegramStorageReply(err)
		}
		return "已撤销授权 " + args[0]
	default:
		return "未知命令。发送 /help 查看用法。"
	}
}

func (b *telegramBot) issue(ctx context.Context, messageID int64, args []string) string {
	if len(args) < 3 {
		return issueUsage + "\n\n示例\n/issue 203.0.113.20,2001:db8::20 2027-12-31T23:59:59+08:00 customer@example.com 年付"
	}
	addresses := strings.Split(args[0], ",")
	if len(addresses) > maxPanelIPs {
		return "每个授权最多登记 16 个面板 IP。"
	}
	ips := make([]netip.Addr, 0, len(addresses))
	for _, address := range addresses {
		ip, err := netip.ParseAddr(address)
		if err != nil {
			return "请输入面板的直连 IPv4 或 IPv6。多个地址用逗号分隔。"
		}
		ips = append(ips, ip)
	}
	ips, err := normalizePanelIPs(ips)
	if err != nil {
		return "请输入面板的直连 IPv4 或 IPv6，地址中无需方括号或网卡名称。"
	}
	expiry, err := parseExpiry(args[1])
	if err != nil {
		return expiryHint
	}
	customer := licenseCustomer{Email: args[2], Remark: strings.Join(args[3:], " ")}
	if err := customer.normalize(); err != nil {
		return telegramStorageReply(err)
	}
	// Reprocessing a Telegram message after a crash must not issue another code.
	digest := sha256.Sum256([]byte(fmt.Sprintf("telegram-license:%d:%d:%d", b.user.ID, b.adminID, messageID)))
	id := base64.RawURLEncoding.EncodeToString(digest[:16])
	code, err := b.store.issueWithID(ctx, id, expiry, ips, customer)
	if errors.Is(err, errLicenseExists) {
		return "这条消息已签发授权 " + id + "。授权码仅在签发时显示。"
	}
	if err != nil {
		return telegramStorageReply(err) + "\n可用 /find " + id + " 查看这次签发是否已入库。"
	}
	return fmt.Sprintf("授权已签发\n\n授权 ID：%s\n授权码：%s\n面板 IP：%s\n到期时间（UTC）：%s\n客户邮箱：%s\n备注：%s",
		id, code, joinPanelIPs(ips, ", "), expiry.UTC().Format(time.RFC3339),
		customer.Email, licenseDisplayValue(customer.Remark))
}

func (b *telegramBot) find(ctx context.Context, args []string) string {
	if len(args) == 0 || len(args) > 2 {
		return findUsage
	}
	if len(args) == 1 && validNonce(args[0]) {
		record, err := b.store.licenseByID(ctx, args[0])
		if err != nil {
			return telegramStorageReply(err)
		}
		return formatLicenseRecord(record, time.Now())
	}
	email, err := normalizeCustomerEmail(args[0])
	if err != nil {
		return findUsage
	}
	var afterID string
	if len(args) == 2 {
		afterID = args[1]
		if !validNonce(afterID) {
			return findUsage
		}
	}
	records, err := b.store.licensesByEmail(ctx, email, afterID)
	if err != nil {
		return telegramStorageReply(err)
	}
	if len(records) == 0 {
		return "没有找到授权记录。"
	}
	now := time.Now()
	lines := make([]string, 0, licenseQueryPageSize+1)
	for _, record := range records[:min(len(records), licenseQueryPageSize)] {
		lines = append(lines, formatLicenseRecord(record, now))
	}
	if len(records) > licenseQueryPageSize {
		lines = append(lines, fmt.Sprintf("下一页\n/find %s %s", email, records[licenseQueryPageSize-1].ID))
	}
	return strings.Join(lines, "\n\n")
}

func (b *telegramBot) renew(ctx context.Context, args []string) string {
	if len(args) != 2 || !validNonce(args[0]) {
		return renewUsage
	}
	expiry, err := parseExpiry(args[1])
	if err != nil {
		return expiryHint
	}
	if err := b.store.extend(ctx, args[0], expiry); err != nil {
		return telegramStorageReply(err)
	}
	record, err := b.store.licenseByID(ctx, args[0])
	if err != nil {
		return "续期请求已写入。发送 /find " + args[0] + " 查看当前到期时间。"
	}
	until := time.Unix(record.ExpiresAt, 0).UTC().Format(time.RFC3339)
	if record.ExpiresAt > expiry.Unix() {
		return "保留较晚的到期时间（UTC）：" + until
	}
	return "已续期至（UTC）：" + until
}

func formatLicenseRecord(record licenseRecord, now time.Time) string {
	status := "有效"
	switch {
	case record.Revoked:
		status = "已撤销"
	case record.ExpiresAt <= now.Unix():
		status = "已过期"
	case record.PanelIPs == "":
		status = "待绑定面板"
	}
	return fmt.Sprintf("授权 ID：%s\n状态：%s\n面板 IP：%s\n到期时间（UTC）：%s\n客户邮箱：%s\n备注：%s",
		record.ID, status, licenseDisplayValue(strings.ReplaceAll(record.PanelIPs, ",", ", ")),
		time.Unix(record.ExpiresAt, 0).UTC().Format(time.RFC3339),
		licenseDisplayValue(record.Email), licenseDisplayValue(record.Remark))
}

func licenseDisplayValue(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

func telegramStorageReply(err error) string {
	switch {
	case errors.Is(err, errCustomerEmail):
		return "请填写有效的客户邮箱。"
	case errors.Is(err, errCustomerRemark):
		return "备注请控制在一行、300 字以内。"
	case errors.Is(err, errLicenseNotFound):
		return "未找到该授权 ID。"
	case errors.Is(err, errLicenseRevoked):
		return "该授权已撤销，无法续期。"
	case errors.Is(err, errCacheInvalidation):
		return "缓存清理失败，本次更改已回滚，请在 Redis 恢复后重试。"
	}
	var mysqlErr *mysqldriver.MySQLError
	if errors.As(err, &mysqlErr) {
		log.Printf("Telegram license operation failed (MySQL %d)", mysqlErr.Number)
	} else {
		log.Printf("Telegram license operation failed (%T)", err)
	}
	return "操作失败，请检查授权服务日志后重试。"
}
