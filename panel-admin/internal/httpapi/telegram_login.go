package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const telegramLoginCookie = "panel_telegram_login"

func (s *Server) registerTelegramLoginAPI(user *gin.RouterGroup) {
	s.Router.POST("/api/user/telegram-login/start", s.startTelegramLogin)
	s.Router.GET("/api/user/telegram-login/status", s.telegramLoginStatus)
	s.Router.POST("/api/user/telegram-login/cancel", s.cancelTelegramLogin)
	s.Router.POST("/api/user/telegram-login/complete", s.completeTelegramLogin)
	user.POST("/telegram/login", s.setTelegramLogin)
}
func telegramLoginProof(c *gin.Context) (string, string) {
	value, err := c.Cookie(telegramLoginCookie)
	if err != nil {
		return "", ""
	}
	id, token, ok := strings.Cut(value, ".")
	if !ok || !store.ValidTelegramLoginID(id) || !validSubscriptionToken(token) {
		return "", ""
	}
	return id, secret.Hash("telegram-login-browser:" + token)
}
func (s *Server) telegramLoginCookie(c *gin.Context, value string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: telegramLoginCookie, Value: value, Path: "/api/user/telegram-login", HttpOnly: true, Secure: s.Config.SecureCookie, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func browserLabel(agent string) string {
	for _, pair := range []struct{ match, label string }{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(agent, pair.match) {
			return pair.label
		}
	}
	return "浏览器"
}
func (s *Server) startTelegramLogin(c *gin.Context) {
	if !s.checkOrigin(c) || !s.portalLimit(c, "telegram-login-start:"+secret.Hash(c.ClientIP()), 5, 60) {
		return
	}
	if !s.Messages.Enabled() {
		bad(c, "Telegram 登录暂未启用")
		return
	}
	id, hash := telegramLoginProof(c)
	ch, token, err := s.Store.StartTelegramLogin(c.Request.Context(), id, hash, c.ClientIP(), browserLabel(c.Request.UserAgent()), time.Now().UTC())
	if err != nil {
		fail(c, err)
		return
	}
	s.telegramLoginCookie(c, ch.ID+"."+token, 300)
	writeJSON(c, 201, gin.H{"status": ch.Status, "verification_code": ch.VerificationCode[:4] + "-" + ch.VerificationCode[4:], "expires_at": ch.ExpiresAt, "bot_url": "https://t.me/" + s.Config.Telegram.Username + "?start=login_" + ch.ID})
}
func (s *Server) telegramLoginStatus(c *gin.Context) {
	if !s.Messages.Enabled() {
		writeJSON(c, 503, gin.H{"error": "Telegram 登录暂不可用"})
		return
	}
	id, hash := telegramLoginProof(c)
	if id == "" {
		writeJSON(c, 401, gin.H{"error": store.ErrTelegramLogin.Error()})
		return
	}
	if !s.portalLimit(c, "telegram-login-poll:"+id, 60, 60) {
		return
	}
	ch, err := s.Store.TelegramLoginStatus(c.Request.Context(), id, hash, time.Now().UTC())
	if err != nil {
		telegramLoginFail(c, err)
		return
	}
	view := gin.H{"status": ch.Status, "mfa_required": ch.RequiresMFA, "expires_at": ch.ExpiresAt}
	if ch.Status == "approved" {
		var u store.User
		var a store.PortalAccount
		var b store.TelegramBinding
		db := s.Store.DB.WithContext(c.Request.Context())
		if err = db.First(&u, "id=? AND deleted_at IS NULL", ch.UserID).Error; err == nil {
			err = db.First(&a, "user_id=? AND disabled=FALSE AND session_version=? AND mfa_version=?", ch.UserID, ch.SessionVersion, ch.MFAVersion).Error
		}
		if err == nil {
			err = db.First(&b, "user_id=? AND telegram_id=? AND login_enabled=TRUE AND login_version=?", ch.UserID, ch.TelegramID, ch.BindingVersion).Error
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			view["status"] = "cancelled"
		} else if err != nil {
			fail(c, err)
			return
		} else {
			view["account_name"] = u.Name
			_, domain, _ := strings.Cut(a.Email, "@")
			view["account_hint"] = "***@" + domain
		}
	}
	writeJSON(c, 200, view)
}
func telegramLoginFail(c *gin.Context, err error) {
	if errors.Is(err, store.ErrFactor) {
		writeJSON(c, 401, gin.H{"error": "动态验证码无效、已使用或恢复码不可用"})
		return
	}
	if errors.Is(err, store.ErrTelegramLogin) || errors.Is(err, store.ErrPortalPassword) || errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(c, 401, gin.H{"error": store.ErrTelegramLogin.Error()})
		return
	}
	fail(c, err)
}
func (s *Server) cancelTelegramLogin(c *gin.Context) {
	if !s.checkOrigin(c) {
		return
	}
	id, hash := telegramLoginProof(c)
	if err := s.Store.CancelTelegramLogin(c.Request.Context(), id, hash); err != nil {
		telegramLoginFail(c, err)
		return
	}
	s.telegramLoginCookie(c, "", -1)
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) completeTelegramLogin(c *gin.Context) {
	if !s.checkOrigin(c) || !s.portalLimit(c, "telegram-login-complete:"+secret.Hash(c.ClientIP()), 20, 60) {
		return
	}
	if !s.Messages.Enabled() {
		bad(c, "Telegram 登录暂未启用")
		return
	}
	id, hash := telegramLoginProof(c)
	if id == "" {
		telegramLoginFail(c, store.ErrTelegramLogin)
		return
	}
	if !s.portalLimit(c, "telegram-login-factor:"+id, 10, 60) {
		return
	}
	var input struct {
		Confirm bool   `json:"confirm"`
		Code    string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	if !input.Confirm {
		bad(c, "请确认这是你要登录的账户")
		return
	}
	now := time.Now().UTC()
	ch, err := s.Store.TelegramLoginStatus(c.Request.Context(), id, hash, now)
	if err != nil {
		telegramLoginFail(c, err)
		return
	}
	if ch.Status != "approved" {
		telegramLoginFail(c, store.ErrTelegramLogin)
		return
	}
	if ch.RequiresMFA && input.Code == "" {
		writeJSON(c, 200, gin.H{"mfa_required": true})
		return
	}
	token := secret.Token()
	agent := strings.ToValidUTF8(c.Request.UserAgent(), "")
	runes := []rune(agent)
	if len(runes) > 500 {
		agent = string(runes[:500])
	}
	row := store.PortalLoginSession{ID: secret.Hash(token), IP: c.ClientIP(), UserAgent: agent, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(8 * time.Hour)}
	u, a, err := s.Store.CompleteTelegramLogin(c.Request.Context(), id, hash, input.Code, row, now)
	if err != nil {
		telegramLoginFail(c, err)
		return
	}
	sess := portalSession{Role: "user", UserID: u.ID, Version: a.SessionVersion, CSRF: secret.Token()}
	raw, err := json.Marshal(sess)
	if err == nil {
		err = s.Redis.Set(c.Request.Context(), s.key("user-session:"+secret.Hash(token)), raw, 8*time.Hour).Err()
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
		defer cancel()
		s.Store.DB.WithContext(cleanup).Model(&store.PortalLoginSession{}).Where("id=?", row.ID).Update("revoked_at", time.Now().UTC())
		s.Redis.Del(cleanup, s.key("user-session:"+secret.Hash(token)))
		s.telegramLoginCookie(c, "", -1)
		writeJSON(c, 503, gin.H{"error": "登录服务暂不可用，请重新发起 Telegram 登录"})
		return
	}
	s.telegramLoginCookie(c, "", -1)
	s.portalCookie(c, token, 8*3600)
	writeJSON(c, 200, gin.H{"role": "user", "name": u.Name, "email": a.Email, "email_verified_at": a.EmailVerifiedAt, "csrf_token": sess.CSRF})
}
func (s *Server) setTelegramLogin(c *gin.Context) {
	if !s.Messages.Enabled() {
		bad(c, "Telegram 尚未配置")
		return
	}
	a := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("telegram-security:%d", a.UserID), 5, 60) {
		return
	}
	var input struct {
		Enabled  bool   `json:"enabled"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	if err := s.Store.SetTelegramLogin(c.Request.Context(), a.UserID, a.SessionVersion, input.Enabled, input.Password, input.Code, c.ClientIP(), time.Now().UTC()); err != nil {
		if errors.Is(err, store.ErrFactor) || errors.Is(err, store.ErrPortalPassword) {
			bad(c, "当前密码或双重认证码不正确")
		} else {
			commerceFail(c, err)
		}
		return
	}
	writeJSON(c, 200, gin.H{"ok": true, "login_enabled": input.Enabled})
}
