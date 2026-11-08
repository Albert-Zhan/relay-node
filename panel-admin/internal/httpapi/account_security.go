package httpapi

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type totpSetup struct {
	Secret            string
	Version, Revision int64
}

func sessionHash(c *gin.Context) string {
	token, _ := c.Cookie(portalCookieName)
	return secret.Hash(token)
}
func (s *Server) securityState(c *gin.Context) {
	account := portalAccount(c)
	var remaining int64
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.PortalRecoveryCode{}).Where("user_id = ? AND used_at IS NULL", account.UserID).Count(&remaining).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"totp_enabled": account.TOTPEnabledAt != nil, "enabled_at": account.TOTPEnabledAt, "recovery_remaining": remaining})
}
func (s *Server) setupTOTP(c *gin.Context) {
	a := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("totp:%d", a.UserID), 5, 60) {
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !bind(c, &input) {
		return
	}
	if a.TOTPEnabledAt != nil || len(input.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(input.Password)) != nil {
		bad(c, "当前密码不正确或已启用双重认证")
		return
	}
	setup := totpSetup{Secret: otp.Secret(), Version: a.SessionVersion, Revision: a.MFAVersion}
	raw, _ := json.Marshal(setup)
	if err := s.Redis.Set(c.Request.Context(), s.key(fmt.Sprintf("totp-setup:%d", a.UserID)), s.Store.Box.Seal(raw, "portal.totp.pending.v1"), 10*time.Minute).Err(); err != nil {
		fail(c, err)
		return
	}
	site, err := s.Store.PortalSite(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	uri := otp.URI(site.Name, a.Email, setup.Secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 320)
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"secret": setup.Secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "expires_in": 600})
}
func (s *Server) changeTOTP(c *gin.Context) {
	a := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("totp:%d", a.UserID), 5, 60) {
		return
	}
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	action := c.Param("action")
	if action != "enable" && action != "disable" && action != "recovery" {
		bad(c, "不支持的双重认证操作")
		return
	}
	key := s.key(fmt.Sprintf("totp-setup:%d", a.UserID))
	setupSecret := ""
	if action == "enable" {
		raw, err := s.Redis.Get(c.Request.Context(), key).Bytes()
		if errors.Is(err, redis.Nil) {
			bad(c, "设置已过期，请重新获取二维码")
			return
		}
		if err != nil {
			fail(c, err)
			return
		}
		raw, err = s.Store.Box.Open(raw, "portal.totp.pending.v1")
		var setup totpSetup
		if err != nil || json.Unmarshal(raw, &setup) != nil || setup.Version != a.SessionVersion || setup.Revision != a.MFAVersion {
			bad(c, "设置已失效，请重新开始")
			return
		}
		setupSecret = setup.Secret
	}
	codes, err := s.Store.ChangeMFA(c.Request.Context(), a.UserID, a.SessionVersion, sessionHash(c), input.Password, input.Code, action, setupSecret, c.ClientIP(), time.Now().UTC())
	if err != nil {
		if errors.Is(err, store.ErrFactor) || errors.Is(err, store.ErrPortalPassword) {
			bad(c, "当前密码、动态验证码或恢复码无效，验证码不能重复使用")
		} else {
			fail(c, err)
		}
		return
	}
	s.Redis.Del(c.Request.Context(), key)
	writeJSON(c, 200, gin.H{"ok": true, "recovery_codes": codes, "other_sessions_revoked": true})
}
func (s *Server) listPortalSessions(c *gin.Context) {
	a := portalAccount(c)
	rows := []store.PortalLoginSession{}
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("user_id = ? AND session_version = ? AND revoked_at IS NULL AND expires_at > ?", a.UserID, a.SessionVersion, time.Now().UTC()).Order("created_at DESC,id DESC").Limit(25).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		rows[i].Current = rows[i].ID == sessionHash(c)
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) revokePortalSessions(c *gin.Context) {
	a := portalAccount(c)
	var input struct {
		ID string `json:"id"`
	}
	if !bind(c, &input) {
		return
	}
	if input.ID != "others" && !validSubscriptionToken(input.ID) {
		bad(c, "无效会话编号")
		return
	}
	if !s.portalLimit(c, fmt.Sprintf("sessions:%d", a.UserID), 10, 60) {
		return
	}
	if err := s.Store.RevokePortalSessions(c.Request.Context(), a.UserID, a.SessionVersion, sessionHash(c), input.ID, c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	if input.ID == sessionHash(c) {
		s.Redis.Del(c.Request.Context(), s.key("user-session:"+input.ID))
		s.portalCookie(c, "", -1)
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) savePortalProfile(c *gin.Context) {
	var input struct {
		Name string `json:"name"`
	}
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 || strings.ContainsFunc(input.Name, unicode.IsControl) {
		bad(c, "姓名长度必须为 1–100 字节")
		return
	}
	a := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("profile:%d", a.UserID), 10, 60) {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		// Compare the account version under the user lock through the shared operation.
		return s.Store.SavePortalNameTx(tx, a.UserID, a.SessionVersion, input.Name, c.ClientIP())
	})
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"name": input.Name})
}
func (s *Server) resetPortalMFA(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var input struct {
		Note string `json:"note"`
	}
	if !bind(c, &input) {
		return
	}
	if err := s.Store.ResetPortalMFA(c.Request.Context(), id, adminFrom(c).ID, input.Note, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
