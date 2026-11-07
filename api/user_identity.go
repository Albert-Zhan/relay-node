package api

import (
	"crypto/sha256"
	"fmt"
)

// UserTag scopes accounting and admission to one credential generation.
func UserTag(tag string, user UserInfo) string {
	// Keep UID last for accounting, audit and distributed device-limit parsing.
	// Limits are deliberately excluded: changing them retains authorized sessions.
	generation := sha256.Sum256([]byte(user.UUID + "\x00" + user.Passwd + "\x00" + user.Method))
	return fmt.Sprintf("%s|%s~%x|%d", tag, user.Email, generation[:16], user.UID)
}
