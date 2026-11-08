package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ActivitySettings struct {
	ID                        uint64    `json:"-"`
	SubscriptionRetentionDays int       `json:"subscription_retention_days"`
	DailyReportHourUTC        int       `json:"daily_report_hour_utc"`
	Version                   int64     `json:"version"`
	UpdatedAt                 time.Time `json:"updated_at"`
}

func (ActivitySettings) TableName() string { return "activity_settings" }
func (s *Store) ActivityPolicy(ctx context.Context) (ActivitySettings, error) {
	var p ActivitySettings
	err := s.DB.WithContext(ctx).First(&p, 1).Error
	return p, err
}
func (s *Store) CleanupActivityHistory(ctx context.Context, now time.Time) error {
	p, err := s.ActivityPolicy(ctx)
	if err != nil {
		return err
	}
	for range 10 {
		r := s.DB.WithContext(ctx).Where("created_at < ?", now.AddDate(0, 0, -p.SubscriptionRetentionDays)).Limit(1000).Delete(&SubscriptionAccess{})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected < 1000 {
			break
		}
	}
	for range 10 {
		r := s.DB.WithContext(ctx).Where("expires_at < ?", now.Add(-time.Hour)).Limit(1000).Delete(&TelegramLoginChallenge{})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected < 1000 {
			break
		}
	}
	return s.DB.WithContext(ctx).Where("created_at < ?", now.AddDate(0, 0, -400)).Limit(1000).Delete(&UserUsageReport{}).Error
}
func (s *Store) SaveActivityPolicy(ctx context.Context, p ActivitySettings, actor uint64, ip string) error {
	if p.SubscriptionRetentionDays < 7 || p.SubscriptionRetentionDays > 730 || p.DailyReportHourUTC < 0 || p.DailyReportHourUTC > 23 {
		return commerceError("订阅历史保留天数须为 7–730，日报发送小时须为 UTC 0–23")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old ActivitySettings
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; err != nil {
			return err
		}
		if p.Version != old.Version {
			return commerceError("日志设置已变更，请刷新后重试")
		}
		p.ID, p.Version, p.UpdatedAt = 1, old.Version+1, time.Now().UTC()
		if err := tx.Save(&p).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "activity.settings", "1", ip)
	})
}

type SubscriptionAccess struct {
	ID        uint64    `json:"id"`
	UserID    uint64    `json:"-"`
	Client    string    `json:"client"`
	Format    string    `json:"format"`
	IP        string    `json:"ip"`
	Status    int       `json:"status"`
	CreatedAt time.Time `json:"at"`
}

func (s *Store) SubscriptionHistory(ctx context.Context, user uint64, page, size int) ([]SubscriptionAccess, int64, error) {
	rows := []SubscriptionAccess{}
	var total int64
	if page < 1 || size < 1 || size > 100 {
		return rows, 0, commerceError("无效分页")
	}
	db := s.DB.WithContext(ctx).Model(&SubscriptionAccess{}).Where("user_id=?", user)
	if err := db.Count(&total).Error; err != nil {
		return rows, 0, err
	}
	err := db.Order("created_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error
	return rows, total, err
}

type UserLoginRecord struct {
	AuthMethod string     `json:"auth_method"`
	IP         string     `json:"ip"`
	UserAgent  string     `json:"user_agent"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt time.Time  `json:"last_seen_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func (s *Store) UserLoginHistory(ctx context.Context, user uint64, limit int) ([]UserLoginRecord, error) {
	rows := []UserLoginRecord{}
	if limit < 1 || limit > 100 {
		return rows, commerceError("无效日志数量")
	}
	err := s.DB.WithContext(ctx).Model(&PortalLoginSession{}).Select("auth_method,ip,user_agent,created_at,last_seen_at,expires_at,revoked_at").Where("user_id=?", user).Order("created_at DESC,id DESC").Limit(limit).Scan(&rows).Error
	return rows, err
}

type UsageDay struct {
	Day             string `json:"day"`
	Upload          int64  `json:"upload"`
	Download        int64  `json:"download"`
	BilledUpload    int64  `json:"billed_upload"`
	BilledDownload  int64  `json:"billed_download"`
	BillingComplete bool   `json:"billing_complete"`
}
type UserUsageReport struct {
	UserID          uint64    `gorm:"primaryKey" json:"-"`
	Day             string    `gorm:"primaryKey" json:"day"`
	Upload          int64     `json:"upload"`
	Download        int64     `json:"download"`
	BilledUpload    int64     `json:"billed_upload"`
	BilledDownload  int64     `json:"billed_download"`
	BillingComplete bool      `json:"billing_complete"`
	CreatedAt       time.Time `json:"created_at"`
}

func usageDayTx(tx *gorm.DB, user uint64, day string) (UsageDay, error) {
	d := UsageDay{Day: day}
	err := tx.Model(&DailyUsage{}).Select("COALESCE(SUM(upload),0) upload,COALESCE(SUM(download),0) download,COALESCE(SUM(billed_upload),0) billed_upload,COALESCE(SUM(billed_download),0) billed_download,COALESCE(MIN(billing_complete),1) billing_complete").Where("user_id=? AND day=?", user, day).Scan(&d).Error
	d.Day = day
	return d, err
}
func (s *Store) UsageDay(ctx context.Context, user uint64, day string) (UsageDay, error) {
	return usageDayTx(s.DB.WithContext(ctx), user, day)
}
func UsageReportBody(d UsageDay, u User) string {
	billed := fmt.Sprintf("%.3f GiB", (float64(d.BilledUpload)+float64(d.BilledDownload))/(1<<30))
	if !d.BillingComplete {
		billed += "（仅含新计量部分，历史数据不完整）"
	}
	remaining := "不限量"
	if u.Quota > 0 {
		remaining = fmt.Sprintf("%.3f GiB", float64(max(int64(0), u.Quota-u.Upload-u.Download))/(1<<30))
	}
	return fmt.Sprintf("统计日期：%s（UTC）\n原始上传：%.3f GiB\n原始下载：%.3f GiB\n按倍率计费用量：%s\n当前剩余配额：%s\n\n日报为生成时快照；迟到上报请在用量页面查看。剩余配额按生成时当前套餐计算。", d.Day, float64(d.Upload)/(1<<30), float64(d.Download)/(1<<30), billed, remaining)
}
func (s *Store) ScanUserUsageReports(ctx context.Context, now time.Time) error {
	now = now.UTC()
	p, err := s.ActivityPolicy(ctx)
	if err != nil {
		return err
	}
	if now.Hour() < p.DailyReportHourUTC {
		return nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	day := today.AddDate(0, 0, -1).Format(time.DateOnly)
	var ids []uint64
	if err = s.DB.WithContext(ctx).Raw(`SELECT u.id FROM users u JOIN portal_accounts a ON a.user_id=u.id JOIN notification_preferences p ON p.user_id=u.id WHERE u.deleted_at IS NULL AND u.created_at<? AND a.disabled=FALSE AND p.daily_usage=TRUE AND NOT EXISTS(SELECT 1 FROM user_usage_reports r WHERE r.user_id=u.id AND r.day=?) ORDER BY u.id LIMIT 100`, today, day).Scan(&ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err = s.commerceTx(ctx, func(tx *gorm.DB) error {
			u, e := commerceUser(tx, id, 0)
			if e != nil {
				return e
			}
			var a PortalAccount
			if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "user_id=?", id).Error; e != nil {
				return e
			}
			prefs, e := NotificationPrefsTx(tx, id)
			if e != nil {
				return e
			}
			if a.Disabled || !prefs.DailyUsage {
				return nil
			}
			var existing UserUsageReport
			e = tx.First(&existing, "user_id=? AND day=?", id, day).Error
			if e == nil {
				return nil
			}
			if !errors.Is(e, gorm.ErrRecordNotFound) {
				return e
			}
			d, e := usageDayTx(tx, id, day)
			if e != nil {
				return e
			}
			r := UserUsageReport{UserID: id, Day: day, Upload: d.Upload, Download: d.Download, BilledUpload: d.BilledUpload, BilledDownload: d.BilledDownload, BillingComplete: d.BillingComplete, CreatedAt: now}
			if e = tx.Create(&r).Error; e != nil {
				return e
			}
			return NotificationTx(tx, id, "daily_usage", "每日用量报告 · "+day, UsageReportBody(d, u), fmt.Sprintf("usage:%d:%s", id, day))
		}); err != nil {
			return err
		}
	}
	return nil
}
