package httpapi

import (
	"errors"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/captcha"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"net/url"
)

func (s *Server) checkRegistrationPolicy(c *gin.Context, email, token string, verify bool) (store.RegistrationPolicy, bool) {
	p, err := s.Store.RegistrationPolicy(c.Request.Context())
	if err != nil {
		fail(c, err)
		return p, false
	}
	if !p.Allows(email) {
		bad(c, "此邮箱域名暂不接受注册，请使用其他邮箱")
		return p, false
	}
	if p.CaptchaEnabled && verify {
		if s.Captcha == nil {
			writeJSON(c, 503, gin.H{"error": "注册验证暂不可用，请联系管理员"})
			return p, false
		}
		u, _ := url.Parse(s.Config.PublicURL)
		if err = s.Captcha.Verify(c.Request.Context(), token, c.ClientIP(), u.Hostname(), "register"); err != nil {
			code := 400
			if errors.Is(err, captcha.ErrUnavailable) {
				code = 503
			}
			writeJSON(c, code, gin.H{"error": err.Error()})
			return p, false
		}
	}
	return p, true
}
func (s *Server) registrationPolicy(c *gin.Context) {
	p, err := s.Store.RegistrationPolicy(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"policy": p, "captcha_configured": s.Captcha != nil})
}
func (s *Server) saveRegistrationPolicy(c *gin.Context) {
	var p store.RegistrationPolicy
	if !bind(c, &p) {
		return
	}
	if p.CaptchaEnabled && s.Captcha == nil {
		bad(c, "请先配置 Turnstile Site Key 和 Secret")
		return
	}
	if err := s.Store.SaveRegistrationPolicy(c.Request.Context(), p, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
