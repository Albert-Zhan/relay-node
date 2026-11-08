package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SupportTicket struct {
	ID        uint64     `json:"id"`
	UserID    uint64     `json:"user_id"`
	RequestID string     `json:"-"`
	Subject   string     `json:"subject"`
	Category  string     `json:"category"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at"`
}
type TicketMessage struct {
	ID         uint64    `json:"id"`
	TicketID   uint64    `json:"ticket_id"`
	SenderKind string    `json:"sender_kind"`
	SenderID   uint64    `json:"-"`
	Body       string    `json:"body"`
	RequestID  string    `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
}
type HelpArticle struct {
	ID        uint64    `json:"id"`
	Title     string    `json:"title"`
	Category  string    `json:"category"`
	ClientKey string    `json:"client_key"`
	Platform  string    `json:"platform"`
	Body      string    `json:"body"`
	Published bool      `json:"published"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type ClientGuide struct {
	ID           uint64    `json:"id"`
	ClientKey    string    `json:"client_key"`
	Name         string    `json:"name"`
	Platforms    string    `json:"platforms"`
	Format       string    `json:"format"`
	ImportScheme string    `json:"import_scheme"`
	DownloadURL  string    `json:"download_url"`
	Description  string    `json:"description"`
	Enabled      bool      `json:"enabled"`
	SortOrder    int       `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
type MaintenanceNotice struct {
	ID        uint64     `json:"id"`
	NodeID    uint64     `json:"node_id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Enabled   bool       `json:"enabled"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func ValidPlatform(p string) bool {
	return p == "all" || p == "windows" || p == "macos" || p == "linux" || p == "ios" || p == "android"
}
func ticketText(subject, category, body, request string) error {
	if strings.TrimSpace(subject) == "" || !validText(subject, 150) || strings.ContainsAny(subject, "\r\n") || strings.TrimSpace(body) == "" || !validText(body, 8000) || !commerceKey.MatchString(request) || (category != "general" && category != "technical" && category != "billing") {
		return commerceError("工单标题、分类或内容不正确，内容上限 8000 字节")
	}
	return nil
}
func activeTicketLimit(tx *gorm.DB, user uint64) error {
	var n int64
	if err := tx.Model(&SupportTicket{}).Where("user_id = ? AND status != ?", user, "closed").Count(&n).Error; err != nil {
		return err
	}
	if n >= 10 {
		return commerceError("未关闭工单已达 10 个，请先处理已有工单")
	}
	return nil
}
func (s *Store) CreateTicket(ctx context.Context, user uint64, version int64, subject, category, body, key, ip string) (SupportTicket, error) {
	var result SupportTicket
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	if err := ticketText(subject, category, body, key); err != nil {
		return result, err
	}
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, user, version); err != nil {
			return err
		}
		var old SupportTicket
		err := tx.First(&old, "user_id = ? AND request_id = ?", user, key).Error
		if err == nil {
			var first TicketMessage
			if err = tx.Where("ticket_id = ?", old.ID).Order("id ASC").First(&first).Error; err != nil {
				return err
			}
			if old.Subject != subject || old.Category != category || first.Body != body {
				return commerceError("请求编号已用于另一张工单")
			}
			result = old
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err = activeTicketLimit(tx, user); err != nil {
			return err
		}
		now := time.Now().UTC()
		result = SupportTicket{UserID: user, RequestID: key, Subject: subject, Category: category, Status: "waiting_staff", CreatedAt: now, UpdatedAt: now}
		if err = tx.Create(&result).Error; err != nil {
			return err
		}
		if err = tx.Create(&TicketMessage{TicketID: result.ID, SenderKind: "user", SenderID: user, Body: body, RequestID: key, CreatedAt: now}).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, user, "ticket.create", ip)
	})
	return result, err
}
func (s *Store) UpdateTicket(ctx context.Context, id, user uint64, version int64, actor uint64, action, body, key, ip string) error {
	body = strings.TrimSpace(body)
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if actor == 0 {
			if _, err := commerceUser(tx, user, version); err != nil {
				return err
			}
		} else {
			var row User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, user).Error; err != nil {
				return err
			}
		}
		var ticket SupportTicket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ticket, "id = ? AND user_id = ?", id, user).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		switch action {
		case "reply":
			if body == "" || !validText(body, 8000) || !commerceKey.MatchString(key) {
				return commerceError("请填写回复内容和有效请求编号")
			}
			kind, sender := "user", user
			if actor > 0 {
				kind, sender = "admin", actor
			}
			var existing TicketMessage
			err := tx.First(&existing, "ticket_id = ? AND sender_kind = ? AND sender_id = ? AND request_id = ?", id, kind, sender, key).Error
			if err == nil {
				if existing.Body != body {
					return commerceError("请求编号已用于另一条回复")
				}
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if ticket.Status == "closed" {
				return commerceError("工单已关闭，请先重新打开")
			}
			var count int64
			if err = tx.Model(&TicketMessage{}).Where("ticket_id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count >= 500 {
				return commerceError("此工单回复已达上限，请关闭后创建新工单")
			}
			if err = tx.Create(&TicketMessage{TicketID: id, SenderKind: kind, SenderID: sender, Body: body, RequestID: key, CreatedAt: now}).Error; err != nil {
				return err
			}
			ticket.Status = "waiting_staff"
			if actor > 0 {
				ticket.Status = "waiting_user"
				if err := NotificationTx(tx, user, "ticket", "工单收到回复", fmt.Sprintf("工单 #%d（%s）收到客服回复，请登录用户中心查看。", id, ticket.Subject), fmt.Sprintf("ticket:%d:%d:%s", id, actor, key)); err != nil {
					return err
				}
			}
		case "close":
			if ticket.Status == "closed" {
				return nil
			}
			ticket.Status = "closed"
			ticket.ClosedAt = &now
		case "reopen":
			if ticket.Status != "closed" {
				return nil
			}
			if err := activeTicketLimit(tx, user); err != nil {
				return err
			}
			ticket.Status = "waiting_staff"
			ticket.ClosedAt = nil
		default:
			return commerceError("不支持的工单操作")
		}
		ticket.UpdatedAt = now
		if err := tx.Save(&ticket).Error; err != nil {
			return err
		}
		if actor > 0 {
			return AuditTx(tx, actor, "ticket."+action, fmt.Sprint(id), ip)
		}
		return PortalAuditTx(tx, user, "ticket."+action, ip)
	})
}

var clientKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func (s *Store) SaveHelp(ctx context.Context, row *HelpArticle, actor uint64, ip string) error {
	row.Title = strings.TrimSpace(row.Title)
	row.Category = strings.TrimSpace(row.Category)
	if row.Title == "" || !validText(row.Title, 150) || strings.ContainsAny(row.Title, "\r\n") || row.Category == "" || !validText(row.Category, 50) || !ValidPlatform(row.Platform) || strings.TrimSpace(row.Body) == "" || !validText(row.Body, 30000) || row.SortOrder < -100000 || row.SortOrder > 100000 {
		return commerceError("文章标题、分类、平台或正文不正确，正文上限 30000 字节")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if row.ClientKey != "" {
			var n int64
			if err := tx.Model(&ClientGuide{}).Where("client_key = ?", row.ClientKey).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return commerceError("文章对应的客户端不存在")
			}
		}
		if row.ID > 0 {
			var old HelpArticle
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, row.ID).Error; err != nil {
				return err
			}
			row.CreatedAt = old.CreatedAt
		}
		if err := tx.Save(row).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "help.save", fmt.Sprint(row.ID), ip)
	})
}
func (s *Store) SaveClientGuide(ctx context.Context, row *ClientGuide, actor uint64, ip string) error {
	u, err := url.Parse(row.DownloadURL)
	if !clientKeyPattern.MatchString(row.ClientKey) || strings.TrimSpace(row.Name) == "" || !validText(row.Name, 100) || !validText(row.Description, 2000) || !protocol.KnownFormat(row.Format) || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(row.DownloadURL) > 2048 || row.SortOrder < -100000 || row.SortOrder > 100000 {
		return commerceError("客户端名称、订阅格式或 HTTPS 下载地址不正确")
	}
	if row.ImportScheme != "none" && row.ImportScheme != "clash" && row.ImportScheme != "flclash" && row.ImportScheme != "sing-box" {
		return commerceError("不支持的一键导入协议")
	}
	if ((row.ImportScheme == "clash" || row.ImportScheme == "flclash") && row.Format != "mihomo" && row.Format != "clash") || (row.ImportScheme == "sing-box" && row.Format != "singbox") {
		return commerceError("导入协议与订阅格式不匹配")
	}
	parts := strings.Split(row.Platforms, ",")
	seen := map[string]bool{}
	for _, p := range parts {
		if !ValidPlatform(p) || seen[p] {
			return commerceError("客户端平台不正确或重复")
		}
		seen[p] = true
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if row.ID > 0 {
			var old ClientGuide
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, row.ID).Error; err != nil {
				return err
			}
			if old.ClientKey != row.ClientKey {
				return commerceError("客户端标识不能修改")
			}
			row.CreatedAt = old.CreatedAt
		}
		if err := tx.Save(row).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "client_guide.save", fmt.Sprint(row.ID), ip)
	})
}
func (s *Store) SaveMaintenance(ctx context.Context, row *MaintenanceNotice, actor uint64, ip string) error {
	if strings.TrimSpace(row.Title) == "" || !validText(row.Title, 150) || !validText(row.Body, 8000) || row.StartsAt.IsZero() || (row.EndsAt != nil && !row.EndsAt.After(row.StartsAt)) {
		return commerceError("维护标题、内容或起止时间不正确")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if row.NodeID > 0 {
			var node Node
			if err := tx.First(&node, "id = ? AND deleted_at IS NULL", row.NodeID).Error; err != nil {
				return commerceError("维护节点不存在")
			}
		}
		if row.ID > 0 {
			var old MaintenanceNotice
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, row.ID).Error; err != nil {
				return err
			}
			row.CreatedAt = old.CreatedAt
		}
		if err := tx.Save(row).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "maintenance.save", fmt.Sprint(row.ID), ip)
	})
}
