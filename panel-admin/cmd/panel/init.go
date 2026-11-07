package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
)

func initEnv(path string, out io.Writer) error {
	if filepath.Base(path) != ".env" && !strings.EqualFold(filepath.Ext(path), ".env") {
		return errors.New("environment output filename must be .env or end with .env")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not create .env; existing files are never overwritten")
	}
	dbPassword, redisPassword := secret.Token(), secret.Token()
	data := fmt.Sprintf(`# Generated credentials. Back up this file with the database; do not commit it.
PANEL_LISTEN="0.0.0.0:8080"
PANEL_PUBLIC_URL="http://127.0.0.1:8080"
PANEL_MYSQL_DSN="panel_admin:%s@tcp(mysql:3306)/panel_admin?charset=utf8mb4&parseTime=true&loc=UTC"
PANEL_REDIS_URL="redis://:%s@redis:6379/0"
PANEL_REDIS_PREFIX="panel-admin"
PANEL_MASTER_KEY="%s"
PANEL_ADMIN_NAME="admin"
PANEL_ADMIN_PASSWORD="%s"
PANEL_WEB_DIR="web/dist"
PANEL_TRUSTED_PROXIES=""
PANEL_DB_PASSWORD="%s"
MYSQL_ROOT_PASSWORD="%s"
PANEL_REDIS_PASSWORD="%s"
`, dbPassword, redisPassword, secret.Token(), secret.Token()[:24], dbPassword, secret.Token(), redisPassword)
	_, writeErr := f.WriteString(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(path)
		return err
	}
	_, err = fmt.Fprintln(out, "Created environment file with independent random credentials. Edit PANEL_PUBLIC_URL and keep the file private.")
	if err != nil {
		return err
	}
	return nil
}
