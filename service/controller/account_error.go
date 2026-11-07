package controller

import (
	"fmt"
	"strconv"
	"strings"
)

// AccountError retains the core cause for errors.Is/As without formatting
// credentials embedded in errors returned by core account implementations.
type AccountError struct {
	UID       int
	Operation string
	cause     error
}

func (e *AccountError) Error() string {
	return fmt.Sprintf("user uid=%d operation=%s: account operation failed", e.UID, e.Operation)
}

func (e *AccountError) Unwrap() error { return e.cause }

func accountError(uid int, operation string, err error) error {
	if err == nil {
		return nil
	}
	return &AccountError{UID: uid, Operation: operation, cause: err}
}

func accountUID(email string) int {
	i := strings.LastIndexByte(email, '|')
	if i < 0 {
		return 0
	}
	uid, _ := strconv.Atoi(email[i+1:])
	return uid
}
