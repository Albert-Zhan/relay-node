package httpapi

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type fakeMail struct {
	code string
	sent int
}

func (m *fakeMail) Send(ctx context.Context, to, subject, body string) error {
	m.code = regexp.MustCompile(`[0-9]{8}`).FindString(body)
	m.sent++
	return nil
}
func TestEmailRegistrationRecoveryAndChange(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	old, _ := commercePerson(t, f, "legacy-mail@example.com")
	mailer := &fakeMail{}
	f.app.Mail = mailer
	anon := portalClient{f: f}
	responseMap(t, anon.request("POST", "/api/user/email-code", map[string]any{"purpose": "change", "email": "new@example.com"}, nil), 400)
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("verified@example.com"), nil), 400)
	result := responseMap(t, anon.request("POST", "/api/user/email-code", map[string]any{"purpose": "register", "email": "verified@example.com"}, nil), 202)
	body := portalRegisterBody("verified@example.com")
	body["challenge_id"], body["code"] = result["challenge_id"], mailer.code
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 201)
	var account store.PortalAccount
	f.app.Store.DB.First(&account, "email = ?", "verified@example.com")
	if account.EmailVerifiedAt == nil {
		t.Fatal("registration email not verified")
	}
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 400)
	reset := responseMap(t, anon.request("POST", "/api/user/email-code", map[string]any{"purpose": "reset", "email": "legacy-mail@example.com"}, nil), 202)
	code := mailer.code
	newPass := "new-portal-password-001"
	proof := map[string]any{"challenge_id": reset["challenge_id"], "code": code, "password": newPass, "password_confirmation": newPass}
	responseMap(t, anon.request("POST", "/api/user/reset-password", proof, nil), 200)
	responseMap(t, old.request("GET", "/api/user/profile", nil, nil), 401)
	responseMap(t, anon.request("POST", "/api/user/reset-password", proof, nil), 400)
	current := portalSignIn(t, f, "legacy-mail@example.com", newPass)
	change := responseMap(t, current.request("POST", "/api/user/email/code", map[string]any{"purpose": "change", "email": "changed-mail@example.com", "password": newPass}, nil), 202)
	responseMap(t, current.request("POST", "/api/user/email/confirm", map[string]any{"challenge_id": change["challenge_id"], "code": mailer.code, "password": newPass}, nil), 200)
	responseMap(t, current.request("GET", "/api/user/session", nil, nil), 401)
	updated := portalSignIn(t, f, "changed-mail@example.com", newPass)
	responseMap(t, updated.request("GET", "/api/user/session", nil, nil), 200)
	sent := mailer.sent
	unknown := responseMap(t, anon.request("POST", "/api/user/email-code", map[string]any{"purpose": "reset", "email": "unknown-mail@example.com"}, nil), 202)
	if len(unknown["challenge_id"].(string)) != 64 || mailer.sent != sent {
		t.Fatal("unknown account enumeration/delivery")
	}
}
func TestEmailCodeExhaustionExpiryAndPurposeBinding(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "code-policy@example.com")
	f.app.Mail = &fakeMail{}
	now := time.Now().UTC()
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	row := store.EmailChallenge{ID: id, Purpose: "verify", Email: a.Email, UserID: a.UserID, SessionVersion: a.SessionVersion, CodeHash: f.app.emailHash(id, "12345678"), ExpiresAt: now.Add(time.Minute), CreatedAt: now}
	if err := f.app.Store.DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		responseMap(t, p.request("POST", "/api/user/email/confirm", map[string]any{"challenge_id": id, "code": "00000000"}, nil), 400)
	}
	responseMap(t, p.request("POST", "/api/user/email/confirm", map[string]any{"challenge_id": id, "code": "12345678"}, nil), 400)
	for i, purpose := range []string{"register", "reset", "verify"} {
		id := fmt.Sprintf("%064d", i+1)
		row := store.EmailChallenge{ID: id, Purpose: purpose, Email: a.Email, UserID: a.UserID, SessionVersion: a.SessionVersion, CodeHash: f.app.emailHash(id, "12345678"), ExpiresAt: now.Add(time.Minute), CreatedAt: now}
		if purpose == "verify" {
			row.ExpiresAt = now.Add(-time.Second)
		}
		if err := f.app.Store.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		responseMap(t, p.request("POST", "/api/user/email/confirm", map[string]any{"challenge_id": id, "code": "12345678"}, nil), 400)
	}
}
