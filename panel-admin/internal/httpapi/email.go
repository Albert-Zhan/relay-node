package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/big"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func (s *Server) emailHash(id, code string) string {
	h := hmac.New(sha256.New, s.Config.MasterKey)
	h.Write([]byte("email-code:" + id + ":" + code))
	return hex.EncodeToString(h.Sum(nil))
}
func (s *Server) requestEmailCode(c *gin.Context) {
	if !s.checkOrigin(c) || !s.portalLimit(c, "mail-ip:"+secret.Hash(c.ClientIP()), 10, 3600) {
		return
	}
	if s.Mail == nil {
		writeJSON(c, 503, gin.H{"error": "站点尚未配置邮件服务，请联系管理员"})
		return
	}
	var input struct {
		CaptchaToken string `json:"captcha_token"`
		Purpose      string `json:"purpose"`
		Email        string `json:"email"`
		Password     string `json:"password"`
	}
	if !bind(c, &input) {
		return
	}
	email, err := store.NormalizeEmail(input.Email)
	if err != nil {
		bad(c, err.Error())
		return
	}
	if !s.portalLimit(c, "mail-target:"+secret.Hash(email), 1, 60) || !s.portalLimit(c, "mail-hour:"+secret.Hash(email), 5, 3600) {
		return
	}
	var captchaVersion int64
	if input.Purpose == "register" {
		p, ok := s.checkRegistrationPolicy(c, email, input.CaptchaToken, true)
		if !ok {
			return
		}
		if p.CaptchaEnabled {
			captchaVersion = p.Version
		}
	}
	challenge := store.EmailChallenge{CaptchaPolicyVersion: captchaVersion, ID: secret.Token(), Purpose: input.Purpose, Email: email, ExpiresAt: time.Now().UTC().Add(10 * time.Minute), CreatedAt: time.Now().UTC()}
	deliver := true
	switch input.Purpose {
	case "register":
		site, err := s.Store.PortalSite(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		if !site.RegistrationEnabled {
			writeJSON(c, 403, gin.H{"error": "当前暂未开放注册"})
			return
		}
		var count int64
		if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.PortalAccount{}).Where("email = ?", email).Count(&count).Error; err != nil {
			fail(c, err)
			return
		}
		deliver = count == 0
	case "reset":
		var account store.PortalAccount
		err := s.Store.DB.WithContext(c.Request.Context()).First(&account, "email = ?", email).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, err)
			return
		}
		deliver = err == nil && !account.Disabled
		challenge.UserID, challenge.SessionVersion = account.UserID, account.SessionVersion
	case "verify", "change":
		account := portalAccount(c)
		challenge.UserID, challenge.SessionVersion = account.UserID, account.SessionVersion
		if input.Purpose == "verify" {
			if email != account.Email {
				bad(c, "只能验证当前登录邮箱")
				return
			}
		} else {
			if email == account.Email || len(input.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(input.Password)) != nil {
				bad(c, "当前密码不正确或新邮箱与当前邮箱相同")
				return
			}
			var count int64
			if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.PortalAccount{}).Where("email = ?", email).Count(&count).Error; err != nil {
				fail(c, err)
				return
			}
			if count != 0 {
				bad(c, "邮箱不可用")
				return
			}
		}
	default:
		bad(c, "不支持的验证操作")
		return
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		fail(c, err)
		return
	}
	code := fmt.Sprintf("%08d", n.Int64())
	challenge.CodeHash = s.emailHash(challenge.ID, code)
	if deliver {
		if err := s.Store.DB.WithContext(c.Request.Context()).Create(&challenge).Error; err != nil {
			fail(c, err)
			return
		}
		// Never log codes or SMTP credentials. Delivery failures cannot leave a usable proof.
		if err := s.Mail.Send(c.Request.Context(), email, "账户安全验证码", fmt.Sprintf("你的验证码：%s\n用途：%s\n10 分钟内有效，只能使用一次。若非本人操作，请忽略。", code, input.Purpose)); err != nil {
			s.Store.DB.WithContext(c.Request.Context()).Delete(&challenge)
			// Public reset/register responses also cover unknown or unavailable addresses.
			if input.Purpose == "verify" || input.Purpose == "change" {
				writeJSON(c, 503, gin.H{"error": "邮件发送失败，请稍后重试"})
				return
			}
		}
	}
	writeJSON(c, 202, gin.H{"challenge_id": challenge.ID, "expires_in": 600, "message": "如邮箱可用，验证码将发送至该邮箱，请检查收件箱和垃圾邮件。"})
}
func (s *Server) emailProof(c *gin.Context, id, code string) (store.EmailChallenge, store.EmailProof, bool) {
	proof := store.EmailProof{ID: id, Hash: s.emailHash(id, code)}
	if len(id) != 64 || len(code) != 8 {
		bad(c, store.ErrEmailCode.Error())
		return store.EmailChallenge{}, proof, false
	}
	if !s.portalLimit(c, "mail-proof-ip:"+secret.Hash(c.ClientIP()), 30, 3600) {
		return store.EmailChallenge{}, proof, false
	}
	row, err := s.Store.CheckEmailProof(c.Request.Context(), proof)
	if err != nil {
		if errors.Is(err, store.ErrEmailCode) {
			bad(c, err.Error())
		} else {
			fail(c, err)
		}
		return row, proof, false
	}
	return row, proof, true
}
func (s *Server) applyEmailCode(c *gin.Context) {
	if !s.checkOrigin(c) {
		return
	}
	var input struct {
		ChallengeID  string `json:"challenge_id"`
		Code         string `json:"code"`
		Password     string `json:"password"`
		Confirmation string `json:"password_confirmation"`
	}
	if !bind(c, &input) {
		return
	}
	row, proof, ok := s.emailProof(c, input.ChallengeID, input.Code)
	if !ok {
		return
	}
	authenticated := c.FullPath() == "/api/user/email/confirm"
	if authenticated {
		a := portalAccount(c)
		if row.UserID != a.UserID || row.SessionVersion != a.SessionVersion || (row.Purpose != "verify" && row.Purpose != "change") {
			bad(c, store.ErrEmailCode.Error())
			return
		}
	} else if row.Purpose != "reset" {
		bad(c, store.ErrEmailCode.Error())
		return
	}
	if row.Purpose == "reset" && (input.Password != input.Confirmation || len(input.Password) < 12 || len(input.Password) > 72) {
		bad(c, "请确认两次新密码一致，长度为 12–72 字节")
		return
	}
	err := s.Store.ApplyEmailProof(c.Request.Context(), row, proof, input.Password, c.ClientIP())
	if err != nil {
		if errors.Is(err, store.ErrEmailCode) || errors.Is(err, store.ErrPortalPassword) {
			bad(c, "验证码、当前密码无效或会话已失效")
		} else {
			fail(c, err)
		}
		return
	}
	if row.Purpose != "verify" {
		s.portalCookie(c, "", -1)
	}
	writeJSON(c, 200, gin.H{"ok": true, "sign_in_required": row.Purpose != "verify"})
}

func (s *Server) requestPublicEmailCode(c *gin.Context) {
	var input struct {
		CaptchaToken string `json:"captcha_token"`
		Purpose      string `json:"purpose"`
		Email        string `json:"email"`
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		bad(c, "请求格式不正确")
		return
	}
	if json.Unmarshal(raw, &input, json.RejectUnknownMembers(true)) != nil || (input.Purpose != "reset" && input.Purpose != "register") {
		bad(c, "不支持的验证操作")
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	s.requestEmailCode(c)
}
