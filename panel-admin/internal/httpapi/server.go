package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/captcha"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/checkout"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/mailer"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/messaging"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Server struct {
	Captcha  captcha.Verifier
	Messages *messaging.Manager
	Mail     mailer.Sender
	Payments *checkout.Manager
	Config   config.Config
	Store    *store.Store
	Redis    *redis.Client
	Router   *gin.Engine
}
type session struct {
	AdminID uint64 `json:"admin_id"`
	Version int    `json:"version"`
	CSRF    string `json:"csrf"`
}

const cookieName = "panel_session"

func New(cfg config.Config, s *store.Store, r *redis.Client) (*Server, error) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, errors.New("invalid trusted proxy configuration")
	}
	app := &Server{Config: cfg, Store: s, Redis: r, Router: router}
	if cfg.Captcha.Secret != "" {
		app.Captcha = captcha.Turnstile{Secret: cfg.Captcha.Secret}
	}
	gateways, err := payments.New(cfg)
	if err != nil {
		return nil, err
	}
	app.Payments = &checkout.Manager{Store: s, Gateways: gateways}
	if cfg.Mail.Address != "" {
		app.Mail = mailer.SMTP{Config: cfg.Mail}
	}
	app.Messages = &messaging.Manager{Store: s, Redis: r, Config: cfg, Mail: app.Mail}
	if cfg.Telegram.Token != "" {
		app.Messages.Bot = &telegram.Client{Token: cfg.Telegram.Token}
	}
	router.Use(func(c *gin.Context) {
		defer func() {
			if recover() != nil {
				log.Print("HTTP handler failed")
				abortJSON(c, 500, gin.H{"error": "服务处理失败"})
			}
		}()
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	router.GET("/healthz", func(c *gin.Context) {
		db, err := s.DB.DB()
		if err != nil || db.PingContext(c.Request.Context()) != nil || r.Ping(c.Request.Context()).Err() != nil {
			writeJSON(c, 503, gin.H{"status": "unavailable"})
			return
		}
		writeJSON(c, 200, gin.H{"status": "ok"})
	})
	router.POST("/api/admin/login", app.login)
	admin := router.Group("/api/admin", app.authenticate)
	admin.GET("/session", func(c *gin.Context) {
		a := adminFrom(c)
		sess := c.MustGet("session").(session)
		writeJSON(c, 200, gin.H{"role": "admin", "name": a.Name, "csrf_token": sess.CSRF})
	})
	admin.POST("/logout", app.logout)
	admin.POST("/password", app.changePassword)
	admin.GET("/security", app.adminSecurity)
	admin.POST("/security/setup", app.setupAdminTOTP)
	admin.POST("/security/:action", app.changeAdminTOTP)
	admin.GET("/dashboard", app.dashboard)
	admin.GET("/certificates", app.listCertificates)
	admin.POST("/certificates", app.saveCertificate)
	admin.PUT("/certificates/:id", app.saveCertificate)
	admin.POST("/certificates/:id/check", app.checkCertificate)
	admin.DELETE("/certificates/:id", app.deleteCertificate)
	managed := router.Group("/api/node/v1", app.managedNodeAuth)
	managed.GET("/certificate", app.nodeCertificate)
	managed.POST("/certificate/status", app.reportCertificate)
	admin.GET("/nodes", app.listNodes)
	admin.GET("/nodes/:id", app.getNode)
	admin.GET("/nodes/:id/runtime", app.getNodeRuntime)
	admin.POST("/nodes", app.saveNode)
	admin.PUT("/nodes/:id", app.saveNode)
	admin.DELETE("/nodes/:id", app.deleteNode)
	admin.POST("/nodes/:id/rotate-key", app.rotateNodeKey)
	admin.POST("/nodes/:id/reset-traffic", app.resetNodeTraffic)
	admin.POST("/nodes/:id/status", app.nodeStatus)
	admin.GET("/users", app.listUsers)
	admin.GET("/users/:id", app.getUser)
	admin.POST("/users", app.saveUser)
	admin.PUT("/users/:id", app.saveUser)
	admin.DELETE("/users/:id", app.deleteUser)
	admin.POST("/users/:id/reset-traffic", app.resetUserTraffic)
	admin.POST("/users/:id/rotate-credentials", app.rotateUserCredentials)
	admin.POST("/users/:id/status", app.userStatus)
	admin.GET("/users/:id/connections", app.userConnections)
	admin.GET("/users/:id/subscription", app.subscriptionInfo)
	admin.POST("/users/:id/subscription", func(c *gin.Context) { app.changeSubscription(c, "create") })
	admin.POST("/users/:id/subscription/rotate", func(c *gin.Context) { app.changeSubscription(c, "rotate") })
	admin.POST("/users/:id/subscription/status", func(c *gin.Context) { app.changeSubscription(c, "status") })
	router.GET("/sub/:token", app.subscription)
	router.GET("/sub/:token/:format", app.subscription)
	router.HEAD("/sub/:token", app.subscription)
	router.HEAD("/sub/:token/:format", app.subscription)
	admin.GET("/online", app.online)
	admin.GET("/audits", app.audits)
	admin.GET("/detection/rules", app.listDetectionRules)
	admin.POST("/detection/rules", app.saveDetectionRule)
	admin.PUT("/detection/rules/:id", app.saveDetectionRule)
	admin.DELETE("/detection/rules/:id", app.deleteDetectionRule)
	admin.POST("/detection/test", app.testDetectionRule)
	admin.GET("/detection/status", app.detectionStatus)
	admin.GET("/detection/retention", app.getDetectionRetention)
	admin.PUT("/detection/retention", app.saveDetectionRetention)
	admin.GET("/detection/logs", app.listDetectionLogs)
	admin.POST("/detection/logs/cleanup", app.cleanupDetectionLogs)
	managed.POST("/traffic", app.managedTraffic)
	managed.POST("/status", app.managedRuntime)
	app.registerNodeAPI()
	app.registerPortalAPI(admin)
	app.registerOperationsAPI(admin)
	admin.GET("/registration-policy", app.registrationPolicy)
	admin.PUT("/registration-policy", app.saveRegistrationPolicy)
	router.GET("/api/public/capabilities", app.paymentCapabilities)
	admin.GET("/payments", app.adminPayments)
	admin.POST("/payments/:id/query", app.adminQueryPayment)
	admin.POST("/payments/:id/fulfill", app.adminRetryPaymentDelivery)
	admin.GET("/capabilities", app.paymentCapabilities)
	router.POST("/api/payment/:provider/notify", app.paymentNotify)
	router.NoRoute(app.static)
	return app, nil
}

func bind(c *gin.Context, target any) bool {
	d := jsontext.NewDecoder(c.Request.Body)
	if json.UnmarshalDecode(d, target, json.RejectUnknownMembers(true)) != nil {
		writeJSON(c, 400, gin.H{"error": "请求格式或字段不正确"})
		return false
	}
	if json.UnmarshalDecode(d, new(any)) != io.EOF {
		writeJSON(c, 400, gin.H{"error": "请求只能包含一个 JSON 对象"})
		return false
	}
	return true
}
func fail(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(c, 404, gin.H{"error": "记录不存在"})
	} else if errors.Is(err, gorm.ErrDuplicatedKey) {
		writeJSON(c, 409, gin.H{"error": "记录已存在，请刷新后重试"})
	} else {
		log.Print("storage operation failed")
		writeJSON(c, 503, gin.H{"error": "存储暂时不可用，请稍后重试"})
	}
}
func bad(c *gin.Context, message string) { writeJSON(c, 400, gin.H{"error": message}) }
func idFrom(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		bad(c, "无效 ID")
		return 0, false
	}
	return id, true
}
func pagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 || page > 100000 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	return page, size
}
func adminFrom(c *gin.Context) store.Admin { return c.MustGet("admin").(store.Admin) }
func (s *Server) key(value string) string  { return s.Config.RedisPrefix + ":" + value }
func (s *Server) checkOrigin(c *gin.Context) bool {
	if origin := c.GetHeader("Origin"); origin != "" && origin != s.Config.PublicURL {
		abortJSON(c, 403, gin.H{"error": "请求来源不匹配"})
		return false
	}
	return true
}

func (s *Server) authenticate(c *gin.Context) {
	token, err := c.Cookie(cookieName)
	if err != nil || len(token) != 64 {
		abortJSON(c, 401, gin.H{"error": "请先登录"})
		return
	}
	raw, err := s.Redis.Get(c.Request.Context(), s.key("session:"+secret.Hash(token))).Bytes()
	if errors.Is(err, redis.Nil) {
		abortJSON(c, 401, gin.H{"error": "登录已过期"})
		return
	}
	if err != nil {
		abortJSON(c, 503, gin.H{"error": "会话服务暂时不可用"})
		return
	}
	var sess session
	if json.Unmarshal(raw, &sess) != nil {
		c.AbortWithStatus(401)
		return
	}
	var admin store.Admin
	if err := s.Store.DB.WithContext(c.Request.Context()).Select("id", "name", "session_version", "mfa_version", "totp_enabled_at").First(&admin, sess.AdminID).Error; err != nil || admin.SessionVersion != sess.Version {
		abortJSON(c, 401, gin.H{"error": "登录已失效"})
		return
	}
	var active int64
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.AdminLoginSession{}).Where("id=? AND admin_id=? AND session_version=? AND revoked_at IS NULL AND expires_at>?", secret.Hash(token), admin.ID, sess.Version, time.Now().UTC()).Count(&active).Error; err != nil {
		abortJSON(c, 503, gin.H{"error": "会话服务暂时不可用"})
		return
	}
	if active != 1 {
		abortJSON(c, 401, gin.H{"error": "登录已失效，请重新登录"})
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
	c.Set("admin", admin)
	c.Set("session", sess)
	c.Next()
}

var loginLimiter = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],60) end; return n`)

func (s *Server) login(c *gin.Context) {
	if !s.checkOrigin(c) {
		return
	}
	n, err := loginLimiter.Run(c.Request.Context(), s.Redis, []string{s.key("login:" + secret.Hash(c.ClientIP()))}).Int()
	if err != nil {
		writeJSON(c, 503, gin.H{"error": "登录服务暂时不可用"})
		return
	}
	if n > 10 {
		c.Header("Retry-After", "60")
		writeJSON(c, 429, gin.H{"error": "尝试次数过多，请稍后重试"})
		return
	}
	var input struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	if len(input.Name) > 64 || len(input.Password) > 72 {
		writeJSON(c, 401, gin.H{"error": "用户名或密码不正确"})
		return
	}
	var admin store.Admin
	err = s.Store.DB.WithContext(c.Request.Context()).Where("name = ?", input.Name).First(&admin).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, err)
		return
	}
	hash := admin.PasswordHash
	if hash == "" {
		hash = "$2a$10$7EqJtq98hPqEX7fNZaFWoO5MbpY/hc4MWjZCv1g92RCxV5Va6s5ra"
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil || admin.ID == 0 {
		writeJSON(c, 401, gin.H{"error": "用户名或密码不正确"})
		return
	}
	if admin.TOTPEnabledAt != nil && input.Code == "" {
		writeJSON(c, 200, gin.H{"mfa_required": true})
		return
	}
	token := secret.Token()
	now := time.Now().UTC()
	if err := s.Store.CreateAdminSession(c.Request.Context(), store.AdminLoginSession{ID: secret.Hash(token), AdminID: admin.ID, SessionVersion: admin.SessionVersion, CreatedAt: now, ExpiresAt: now.Add(8 * time.Hour)}, admin.MFAVersion, admin.PasswordHash, input.Code, c.ClientIP()); err != nil {
		if errors.Is(err, store.ErrFactor) || errors.Is(err, store.ErrPortalPassword) {
			writeJSON(c, 401, gin.H{"error": "用户名、密码或双重认证码不正确"})
		} else {
			fail(c, err)
		}
		return
	}
	sess := session{AdminID: admin.ID, Version: admin.SessionVersion, CSRF: secret.Token()}
	data, _ := json.Marshal(sess)
	if err := s.Redis.Set(c.Request.Context(), s.key("session:"+secret.Hash(token)), data, 8*time.Hour).Err(); err != nil {
		writeJSON(c, 503, gin.H{"error": "会话服务暂时不可用"})
		return
	}

	s.setCookie(c, token, 8*3600)
	writeJSON(c, 200, gin.H{"role": "admin", "name": admin.Name, "csrf_token": sess.CSRF})
}

func (s *Server) setCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: s.Config.SecureCookie, SameSite: http.SameSiteStrictMode})
}
func (s *Server) logout(c *gin.Context) {
	token, _ := c.Cookie(cookieName)
	if err := s.Redis.Del(c.Request.Context(), s.key("session:"+secret.Hash(token))).Err(); err != nil {
		fail(c, err)
		return
	}
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.AdminLoginSession{}).Where("id=? AND admin_id=?", secret.Hash(token), adminFrom(c).ID).Update("revoked_at", time.Now().UTC()).Error; err != nil {
		fail(c, err)
		return
	}
	s.setCookie(c, "", -1)
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) changePassword(c *gin.Context) {
	var input struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if !bind(c, &input) {
		return
	}
	if len(input.Password) < 12 || len(input.Password) > 72 {
		bad(c, "新密码长度必须为 12–72 字节")
		return
	}
	admin := adminFrom(c)
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var actual store.Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&actual, admin.ID).Error; err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(actual.PasswordHash), []byte(input.Current)) != nil {
			return errPassword
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err := tx.Model(&store.Admin{}).Where("id = ?", admin.ID).Updates(map[string]any{"password_hash": string(hash), "session_version": gorm.Expr("session_version + 1")}).Error; err != nil {
			return err
		}
		return store.AuditTx(tx, admin.ID, "admin.password", "session", c.ClientIP())
	})
	if errors.Is(err, errPassword) {
		bad(c, "当前密码不正确")
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	s.setCookie(c, "", -1)
	writeJSON(c, 200, gin.H{"ok": true})
}

var errPassword = errors.New("invalid password")

func (s *Server) static(c *gin.Context) {
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" || strings.HasPrefix(c.Request.URL.Path, "/api/") || strings.HasPrefix(c.Request.URL.Path, "/mod_mu") || strings.HasPrefix(c.Request.URL.Path, "/sub/") || c.Request.URL.Path == "/sub" {
		writeJSON(c, 404, gin.H{"error": "接口不存在"})
		return
	}
	clean := filepath.Clean("/" + c.Request.URL.Path)
	base, err := filepath.Abs(s.Config.WebDir)
	if err != nil {
		c.Status(404)
		return
	}
	path := filepath.Join(base, clean)
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		if strings.HasPrefix(clean, "/assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFile(c.Writer, c.Request, path)
		return
	}
	if filepath.Ext(clean) != "" {
		c.Status(404)
		return
	}
	index := filepath.Join(base, "index.html")
	if _, err := os.Stat(index); err != nil {
		writeJSON(c, 503, gin.H{"error": "前端尚未构建，请先运行 web/npm run build"})
		return
	}
	http.ServeFile(c.Writer, c.Request, index)
}
