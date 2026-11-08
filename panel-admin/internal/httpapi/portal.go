package httpapi

import (
	"crypto/subtle"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const portalCookieName = "panel_user_session"

type portalSession struct {
	Role    string `json:"role"`
	UserID  uint64 `json:"user_id"`
	Version int64  `json:"version"`
	CSRF    string `json:"csrf"`
}

func portalUser(c *gin.Context) store.User { return c.MustGet("portal_user").(store.User) }
func portalAccount(c *gin.Context) store.PortalAccount {
	return c.MustGet("portal_account").(store.PortalAccount)
}
func (s *Server) registerPortalAPI(admin *gin.RouterGroup) {
	s.Router.GET("/api/public/site", s.publicSite)
	s.Router.POST("/api/user/register", s.portalRegister)
	s.Router.POST("/api/user/login", s.portalLogin)
	s.Router.POST("/api/user/email-code", s.requestPublicEmailCode)
	s.Router.POST("/api/user/reset-password", s.applyEmailCode)
	user := s.Router.Group("/api/user", s.authenticatePortal)
	user.GET("/session", func(c *gin.Context) {
		account := portalAccount(c)
		sess := c.MustGet("portal_session").(portalSession)
		writeJSON(c, 200, gin.H{"role": "user", "name": portalUser(c).Name, "email": account.Email, "email_verified_at": account.EmailVerifiedAt, "csrf_token": sess.CSRF})
	})
	user.POST("/logout", s.portalLogout)
	user.POST("/password", s.portalPassword)
	user.GET("/security", s.securityState)
	user.POST("/security/setup", s.setupTOTP)
	user.POST("/security/:action", s.changeTOTP)
	user.GET("/sessions", s.listPortalSessions)
	user.POST("/sessions/revoke", s.revokePortalSessions)
	user.PUT("/profile", s.savePortalProfile)
	user.POST("/email/code", s.requestEmailCode)
	user.POST("/email/confirm", s.applyEmailCode)
	user.GET("/payments/:id/qr", s.paymentQR)
	user.GET("/orders/:id/payments", func(c *gin.Context) {
		if id, ok := idFrom(c); ok {
			s.orderPayments(c, id, portalUser(c).ID)
		}
	})
	user.GET("/profile", s.portalProfile)
	user.GET("/nodes", s.portalNodes)
	user.GET("/connections", func(c *gin.Context) { s.connectionsFor(c, portalUser(c)) })
	user.GET("/activity", func(c *gin.Context) { s.portalActivityFor(c, portalUser(c).ID) })
	user.GET("/subscription", func(c *gin.Context) { s.subscriptionInfoFor(c, portalUser(c)) })
	for _, action := range []string{"create", "rotate", "status"} {
		path := "/subscription"
		if action != "create" {
			path += "/" + action
		}
		user.POST(path, func(c *gin.Context) { s.portalSubscription(c, action) })
	}
	s.registerCommerceAPI(admin, user)
	s.registerSupportAPI(admin, user)
	s.registerNotificationsAPI(admin, user)
	s.registerTelegramLoginAPI(user)
	s.registerUserActivityAPI(admin, user)
	admin.GET("/site", s.publicSite)
	admin.PUT("/site", s.saveSite)
	admin.POST("/users/:id/mfa/reset", s.resetPortalMFA)
	admin.GET("/users/:id/account", s.getPortalAccount)
	admin.PUT("/users/:id/account", s.savePortalAccount)
	admin.GET("/users/:id/activity", func(c *gin.Context) {
		id, ok := idFrom(c)
		if ok {
			s.portalActivityFor(c, id)
		}
	})
}
func (s *Server) publicSite(c *gin.Context) {
	site, err := s.Store.PortalSite(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, site)
}
func (s *Server) saveSite(c *gin.Context) {
	var input struct {
		Name                string `json:"name"`
		Tagline             string `json:"tagline"`
		Description         string `json:"description"`
		Announcement        string `json:"announcement"`
		SupportURL          string `json:"support_url"`
		RegistrationEnabled bool   `json:"registration_enabled"`
	}
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Tagline = strings.TrimSpace(input.Tagline)
	input.SupportURL = strings.TrimSpace(input.SupportURL)
	if input.Name == "" || len(input.Name) > 100 || len(input.Tagline) > 160 || len(input.Description) > 2000 || len(input.Announcement) > 8000 || len(input.SupportURL) > 2048 || strings.ContainsFunc(input.Name+input.Tagline, unicode.IsControl) {
		bad(c, "站点名称、介绍或公告超出允许范围")
		return
	}
	if input.SupportURL != "" {
		u, err := url.Parse(input.SupportURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			bad(c, "支持链接必须是完整的 HTTPS 地址")
			return
		}
	}
	site := store.PortalSiteSettings{Name: input.Name, Tagline: input.Tagline, Description: input.Description, Announcement: input.Announcement, SupportURL: input.SupportURL, RegistrationEnabled: input.RegistrationEnabled}
	if err := s.Store.SavePortalSite(c.Request.Context(), site, adminFrom(c).ID, c.ClientIP()); err != nil {
		fail(c, err)
		return
	}
	s.publicSite(c)
}

var portalRate = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (s *Server) portalLimit(c *gin.Context, scope string, limit, seconds int64) bool {
	n, err := portalRate.Run(c.Request.Context(), s.Redis, []string{s.key("portal-limit:" + scope)}, seconds).Int64()
	if err != nil {
		writeJSON(c, 503, gin.H{"error": "账户服务暂时不可用"})
		return false
	}
	if n > limit {
		c.Header("Retry-After", fmt.Sprint(seconds))
		writeJSON(c, 429, gin.H{"error": "操作过于频繁，请稍后重试"})
		return false
	}
	return true
}
func (s *Server) portalRegister(c *gin.Context) {
	if !s.checkOrigin(c) || !s.portalLimit(c, "register-ip:"+secret.Hash(c.ClientIP()), 6, 3600) {
		return
	}
	var input struct {
		Name         string `json:"name"`
		Email        string `json:"email"`
		Password     string `json:"password"`
		Confirmation string `json:"password_confirmation"`
		CaptchaToken string `json:"captcha_token"`
		ChallengeID  string `json:"challenge_id"`
		Code         string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 || strings.ContainsFunc(input.Name, unicode.IsControl) {
		bad(c, "姓名长度必须为 1–100 字节")
		return
	}
	email, err := store.NormalizeEmail(input.Email)
	if err != nil {
		bad(c, err.Error())
		return
	}
	if input.Password != input.Confirmation {
		bad(c, "两次输入的密码不一致")
		return
	}
	if len(input.Password) < 12 || len(input.Password) > 72 {
		bad(c, "登录密码长度必须为 12–72 字节")
		return
	}
	site, err := s.Store.PortalSite(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	if !site.RegistrationEnabled {
		writeJSON(c, 403, gin.H{"error": "当前暂未开放注册，请联系管理员"})
		return
	}
	policy, allowed := s.checkRegistrationPolicy(c, email, input.CaptchaToken, s.Mail == nil)
	if !allowed {
		return
	}
	evidence := store.RegistrationEvidence{PolicyVersion: policy.Version, CaptchaVerified: policy.CaptchaEnabled && s.Mail == nil}
	var proofs []store.EmailProof
	if s.Mail != nil {
		row, proof, ok := s.emailProof(c, input.ChallengeID, input.Code)
		if !ok {
			return
		}
		if row.Purpose != "register" || row.Email != email {
			bad(c, store.ErrEmailCode.Error())
			return
		}
		if policy.CaptchaEnabled && row.CaptchaPolicyVersion != policy.Version {
			bad(c, "请完成人机验证后重新获取邮箱验证码")
			return
		}
		evidence.CaptchaVerified = policy.CaptchaEnabled
		proofs = append(proofs, proof)
	}
	account, err := s.Store.RegisterPortalWithPolicy(c.Request.Context(), input.Name, email, input.Password, c.ClientIP(), evidence, proofs...)
	if errors.Is(err, store.ErrRegistrationPolicy) {
		bad(c, err.Error())
		return
	}
	if errors.Is(err, store.ErrEmailCode) {
		bad(c, err.Error())
		return
	}
	if errors.Is(err, store.ErrRegistrationClosed) {
		writeJSON(c, 403, gin.H{"error": "当前暂未开放注册，请联系管理员"})
		return
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		writeJSON(c, 409, gin.H{"error": "邮箱不可用，请登录或联系管理员"})
		return
	}
	var registrationError *store.CommerceError
	if errors.As(err, &registrationError) {
		bad(c, registrationError.Message)
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 201, gin.H{"role": "user", "email": account.Email, "message": "注册成功，请登录后选择套餐，付款后将按订单规则开通服务。"})
}
func (s *Server) portalLogin(c *gin.Context) {
	if !s.checkOrigin(c) || !s.portalLimit(c, "login-ip:"+secret.Hash(c.ClientIP()), 20, 60) {
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	email, emailErr := store.NormalizeEmail(input.Email)
	if !s.portalLimit(c, "login-email:"+secret.Hash(email), 10, 60) {
		return
	}
	if emailErr != nil || len(input.Password) > 72 {
		writeJSON(c, 401, gin.H{"error": "邮箱或密码不正确"})
		return
	}
	var account store.PortalAccount
	err := s.Store.DB.WithContext(c.Request.Context()).First(&account, "email = ?", email).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, err)
		return
	}
	hash := account.PasswordHash
	if hash == "" {
		hash = "$2a$10$7EqJtq98hPqEX7fNZaFWoO5MbpY/hc4MWjZCv1g92RCxV5Va6s5ra"
	}
	validPassword := bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) == nil
	var user store.User
	if account.UserID > 0 {
		err = s.Store.DB.WithContext(c.Request.Context()).First(&user, "id = ? AND deleted_at IS NULL", account.UserID).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, err)
			return
		}
	}
	if !validPassword || account.UserID == 0 || account.Disabled || user.ID == 0 || err != nil {
		writeJSON(c, 401, gin.H{"error": "邮箱或密码不正确，或账户已停用"})
		return
	}
	if account.TOTPEnabledAt != nil && input.Code == "" {
		writeJSON(c, 200, gin.H{"mfa_required": true})
		return
	}
	revision, verified, err := s.Store.PortalLoginFactor(c.Request.Context(), account.UserID, account.SessionVersion, account.PasswordHash, input.Code, time.Now().UTC())
	if err != nil {
		if errors.Is(err, store.ErrFactor) || errors.Is(err, store.ErrPortalPassword) {
			writeJSON(c, 401, gin.H{"error": "动态验证码无效、已使用或恢复码不可用"})
		} else {
			fail(c, err)
		}
		return
	}
	token := secret.Token()
	sess := portalSession{Role: "user", UserID: user.ID, Version: account.SessionVersion, CSRF: secret.Token()}
	raw, err := json.Marshal(sess)
	if err != nil {
		fail(c, err)
		return
	}
	if err = s.Redis.Set(c.Request.Context(), s.key("user-session:"+secret.Hash(token)), raw, 8*time.Hour).Err(); err != nil {
		fail(c, err)
		return
	}
	now := time.Now().UTC()
	agent := strings.ToValidUTF8(c.Request.UserAgent(), "")
	runes := []rune(agent)
	if len(runes) > 500 {
		agent = string(runes[:500])
	}
	if err = s.Store.CreatePortalSession(c.Request.Context(), store.PortalLoginSession{ID: secret.Hash(token), UserID: user.ID, SessionVersion: account.SessionVersion, IP: c.ClientIP(), UserAgent: agent, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(8 * time.Hour)}, revision, verified); err != nil {
		s.Redis.Del(c.Request.Context(), s.key("user-session:"+secret.Hash(token)))
		fail(c, err)
		return
	}
	s.portalCookie(c, token, 8*3600)
	writeJSON(c, 200, gin.H{"role": "user", "name": user.Name, "email": account.Email, "email_verified_at": account.EmailVerifiedAt, "csrf_token": sess.CSRF})
}
func (s *Server) portalCookie(c *gin.Context, token string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: portalCookieName, Value: token, Path: "/api/user", MaxAge: age, HttpOnly: true, Secure: s.Config.SecureCookie, SameSite: http.SameSiteStrictMode})
}
func (s *Server) authenticatePortal(c *gin.Context) {
	token, err := c.Cookie(portalCookieName)
	if err != nil || !validSubscriptionToken(token) {
		abortJSON(c, 401, gin.H{"error": "请先登录用户中心"})
		return
	}
	raw, err := s.Redis.Get(c.Request.Context(), s.key("user-session:"+secret.Hash(token))).Bytes()
	if errors.Is(err, redis.Nil) {
		abortJSON(c, 401, gin.H{"error": "登录已过期"})
		return
	}
	if err != nil {
		abortJSON(c, 503, gin.H{"error": "会话服务暂时不可用"})
		return
	}
	var sess portalSession
	if json.Unmarshal(raw, &sess) != nil || sess.Role != "user" || sess.UserID == 0 || sess.Version < 1 || !validSubscriptionToken(sess.CSRF) {
		abortJSON(c, 401, gin.H{"error": "登录已失效"})
		return
	}
	var account store.PortalAccount
	err = s.Store.DB.WithContext(c.Request.Context()).First(&account, "user_id = ?", sess.UserID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		abortJSON(c, 503, gin.H{"error": "账户服务暂时不可用"})
		return
	}
	if err != nil || account.Disabled || account.SessionVersion != sess.Version {
		abortJSON(c, 401, gin.H{"error": "登录已失效"})
		return
	}
	var user store.User
	err = s.Store.DB.WithContext(c.Request.Context()).First(&user, "id = ? AND deleted_at IS NULL", sess.UserID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			abortJSON(c, 401, gin.H{"error": "账户已失效"})
		} else {
			abortJSON(c, 503, gin.H{"error": "账户服务暂时不可用"})
		}
		return
	}
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
		if !s.checkOrigin(c) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(c.GetHeader("X-CSRF-Token")), []byte(sess.CSRF)) != 1 {
			abortJSON(c, 403, gin.H{"error": "安全令牌无效，请刷新页面"})
			return
		}
	}
	var login store.PortalLoginSession
	err = s.Store.DB.WithContext(c.Request.Context()).First(&login, "id = ? AND user_id = ? AND session_version = ? AND revoked_at IS NULL AND expires_at > ?", secret.Hash(token), sess.UserID, sess.Version, time.Now().UTC()).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			abortJSON(c, 401, gin.H{"error": "登录会话已失效，请重新登录"})
		} else {
			abortJSON(c, 503, gin.H{"error": "会话服务暂时不可用"})
		}
		return
	}
	s.Store.DB.WithContext(c.Request.Context()).Model(&login).Where("last_seen_at < ?", time.Now().UTC().Add(-time.Minute)).Update("last_seen_at", time.Now().UTC())
	c.Set("portal_session", sess)
	c.Set("portal_account", account)
	c.Set("portal_user", user)
	c.Next()
}
func (s *Server) portalLogout(c *gin.Context) {
	a := portalAccount(c)
	if err := s.Store.RevokePortalSessions(c.Request.Context(), a.UserID, a.SessionVersion, sessionHash(c), sessionHash(c), c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	token, _ := c.Cookie(portalCookieName)
	if err := s.Redis.Del(c.Request.Context(), s.key("user-session:"+secret.Hash(token))).Err(); err != nil {
		fail(c, err)
		return
	}
	s.portalCookie(c, "", -1)
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) portalPassword(c *gin.Context) {
	if !s.portalLimit(c, fmt.Sprintf("password:%d", portalUser(c).ID), 5, 60) {
		return
	}
	var input struct {
		Current      string `json:"current"`
		Password     string `json:"password"`
		Confirmation string `json:"password_confirmation"`
	}
	if !bind(c, &input) {
		return
	}
	if len(input.Current) > 72 || len(input.Password) < 12 || len(input.Password) > 72 || input.Password != input.Confirmation {
		bad(c, "请确认两次新密码一致，长度为 12–72 字节")
		return
	}
	account := portalAccount(c)
	err := s.Store.ChangePortalPassword(c.Request.Context(), account.UserID, account.SessionVersion, input.Current, input.Password, c.ClientIP())
	if errors.Is(err, store.ErrPortalPassword) {
		bad(c, "当前密码不正确或会话已失效")
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	s.portalCookie(c, "", -1)
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) portalProfile(c *gin.Context) {
	user := portalUser(c)
	account := portalAccount(c)
	nodes, err := s.Store.EligibleNodes(c.Request.Context(), user, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	var daily []struct {
		Day      string `json:"day"`
		Upload   int64  `json:"upload"`
		Download int64  `json:"download"`
	}
	err = s.Store.DB.WithContext(c.Request.Context()).Model(&store.DailyUsage{}).Select("DATE_FORMAT(day, '%Y-%m-%d') AS day, SUM(upload) AS upload, SUM(download) AS download").Where("user_id = ? AND day >= ?", user.ID, time.Now().UTC().AddDate(0, 0, -6).Format("2006-01-02")).Group("day").Order("day ASC").Scan(&daily).Error
	if err != nil {
		fail(c, err)
		return
	}
	if daily == nil {
		daily = make([]struct {
			Day      string `json:"day"`
			Upload   int64  `json:"upload"`
			Download int64  `json:"download"`
		}, 0)
	}
	writeJSON(c, 200, gin.H{"role": "user", "user": gin.H{"id": user.ID, "name": user.Name, "email": account.Email, "enabled": user.Enabled, "access_state": user.AccessState(time.Now()), "quota": user.Quota, "upload": user.Upload, "download": user.Download, "expires_at": user.ExpiresAt, "speed_limit": user.SpeedLimit, "ip_limit": user.IPLimit, "created_at": user.CreatedAt}, "eligible_nodes": len(nodes), "daily": daily})
}
func (s *Server) portalNodes(c *gin.Context) {
	nodes, _, err := s.clientNodes(c.Request.Context(), portalUser(c), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]gin.H, 0, len(nodes))
	for _, entry := range nodes {
		items = append(items, gin.H{"id": entry.node.ID, "name": entry.node.Name, "protocol": entry.node.Protocol, "transport": entry.settings.Transport, "security": entry.settings.Security})
	}
	writeJSON(c, 200, gin.H{"items": items})
}
func (s *Server) portalActivityFor(c *gin.Context, id uint64) {
	rows := []store.PortalAudit{}
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("user_id = ?", id).Order("id DESC").Limit(20).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) portalSubscription(c *gin.Context, action string) {
	account := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("subscription:%d", account.UserID), 10, 60) {
		return
	}
	enabled, ok := subscriptionChangeInput(c, action)
	if !ok {
		return
	}
	err := s.Store.ChangeOwnSubscription(c.Request.Context(), account.UserID, account.SessionVersion, c.ClientIP(), action, enabled)
	if errors.Is(err, store.ErrPortalPassword) {
		abortJSON(c, 401, gin.H{"error": "登录已失效"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	s.subscriptionInfoFor(c, portalUser(c))
}
func (s *Server) getPortalAccount(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var user store.User
	if err := s.Store.DB.WithContext(c.Request.Context()).Select("id").First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	var account store.PortalAccount
	err := s.Store.DB.WithContext(c.Request.Context()).First(&account, "user_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(c, 200, gin.H{"initialized": false})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"initialized": true, "account": account})
}
func (s *Server) savePortalAccount(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Disabled bool   `json:"disabled"`
	}
	if !bind(c, &input) {
		return
	}
	email, err := store.NormalizeEmail(input.Email)
	if err != nil {
		bad(c, err.Error())
		return
	}
	if input.Password != "" && (len(input.Password) < 12 || len(input.Password) > 72) {
		bad(c, "登录密码长度必须为 12–72 字节")
		return
	}
	err = s.Store.SavePortalAccount(c.Request.Context(), id, email, input.Password, input.Disabled, adminFrom(c).ID, c.ClientIP())
	if errors.Is(err, store.ErrPortalPassword) {
		bad(c, "首次创建门户账户必须设置登录密码")
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	s.getPortalAccount(c)
}
