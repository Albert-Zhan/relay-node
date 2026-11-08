package httpapi

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
)

func adminSessionHash(c *gin.Context) string {
	token, _ := c.Cookie(cookieName)
	return secret.Hash(token)
}
func (s *Server) adminSecurity(c *gin.Context) {
	a := adminFrom(c)
	var n int64
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.AdminRecoveryCode{}).Where("admin_id=? AND used_at IS NULL", a.ID).Count(&n).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"totp_enabled": a.TOTPEnabledAt != nil, "enabled_at": a.TOTPEnabledAt, "recovery_remaining": n})
}
func (s *Server) setupAdminTOTP(c *gin.Context) {
	a := adminFrom(c)
	if !s.portalLimit(c, fmt.Sprintf("admin-totp:%d", a.ID), 5, 60) {
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !bind(c, &input) {
		return
	}
	var actual store.Admin
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&actual, a.ID).Error; err != nil {
		fail(c, err)
		return
	}
	if actual.SessionVersion != a.SessionVersion || actual.TOTPEnabledAt != nil || len(input.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(actual.PasswordHash), []byte(input.Password)) != nil {
		bad(c, "当前密码不正确或已启用双重认证")
		return
	}
	setup := totpSetup{Secret: otp.Secret(), Version: int64(a.SessionVersion), Revision: actual.MFAVersion}
	raw, _ := json.Marshal(setup)
	if err := s.Redis.Set(c.Request.Context(), s.key(fmt.Sprintf("admin-totp-setup:%d", a.ID)), s.Store.Box.Seal(raw, "admin.totp.pending.v1"), 10*time.Minute).Err(); err != nil {
		fail(c, err)
		return
	}
	uri := otp.URI("Panel Admin", actual.Name, setup.Secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 320)
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"secret": setup.Secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "expires_in": 600})
}
func (s *Server) changeAdminTOTP(c *gin.Context) {
	a := adminFrom(c)
	if !s.portalLimit(c, fmt.Sprintf("admin-totp:%d", a.ID), 5, 60) {
		return
	}
	action := c.Param("action")
	if action != "enable" && action != "disable" && action != "recovery" {
		bad(c, "不支持的认证操作")
		return
	}
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	key := s.key(fmt.Sprintf("admin-totp-setup:%d", a.ID))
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
		raw, err = s.Store.Box.Open(raw, "admin.totp.pending.v1")
		var setup totpSetup
		if err != nil || json.Unmarshal(raw, &setup) != nil || setup.Version != int64(a.SessionVersion) || setup.Revision != a.MFAVersion {
			bad(c, "设置已失效，请重新开始")
			return
		}
		setupSecret = setup.Secret
	}
	codes, err := s.Store.ChangeAdminMFA(c.Request.Context(), a.ID, a.SessionVersion, a.MFAVersion, adminSessionHash(c), input.Password, input.Code, action, setupSecret, c.ClientIP(), time.Now().UTC())
	if err != nil {
		if errors.Is(err, store.ErrPortalPassword) || errors.Is(err, store.ErrFactor) {
			bad(c, "当前密码、动态验证码或恢复码无效，验证码不能重复使用")
		} else {
			fail(c, err)
		}
		return
	}
	s.Redis.Del(c.Request.Context(), key)
	writeJSON(c, 200, gin.H{"ok": true, "recovery_codes": codes, "other_sessions_revoked": true})
}
