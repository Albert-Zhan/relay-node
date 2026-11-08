package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	mysqldriver "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	DB  *gorm.DB
	Box *secret.Box
}

func Open(dsn string, key []byte) (*Store, error) {
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		return nil, errors.New("invalid MySQL DSN")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.MultiStatements = false
	cfg.AllowAllFiles = false
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 10 * time.Second
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	db, err := gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), TranslateError: true})
	if err != nil {
		return nil, errors.New("MySQL connection failed")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(3 * time.Minute)
	box, err := secret.New(key)
	if err != nil {
		sqlDB.Close()
		return nil, err
	}
	s := &Store{DB: db, Box: box}
	if err := s.migrate(key); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	db, err := s.DB.DB()
	if err != nil {
		return err
	}
	return db.Close()
}

func (s *Store) migrate(key []byte) error {
	return s.DB.Connection(func(db *gorm.DB) error {
		// Connection pins the SQL connection; create fresh statements so the
		// advisory-lock scan cannot pollute subsequent migration models.
		db = db.Session(&gorm.Session{NewDB: true})
		var locked int
		if err := db.Raw("SELECT GET_LOCK(?, ?)", "panel-admin-migrate", 30).Scan(&locked).Error; err != nil || locked != 1 {
			return errors.New("could not acquire schema migration lock")
		}
		defer db.Exec("SELECT RELEASE_LOCK(?)", "panel-admin-migrate")
		if err := db.Exec("CREATE TABLE IF NOT EXISTS schema_migrations (version INT PRIMARY KEY, checksum CHAR(64) NOT NULL, applied_at DATETIME(6) NOT NULL) ENGINE=InnoDB").Error; err != nil {
			return err
		}
		files, err := migrations.ReadDir("migrations")
		if err != nil {
			return err
		}
		for _, file := range files {
			version, err := strconv.Atoi(strings.SplitN(file.Name(), "_", 2)[0])
			if err != nil {
				return err
			}
			data, err := migrations.ReadFile("migrations/" + file.Name())
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			checksum := hex.EncodeToString(sum[:])
			var applied SchemaMigration
			result := db.First(&applied, "version = ?", version)
			if result.Error == nil {
				if applied.Checksum != checksum {
					return errors.New("applied migration was modified; add a new migration instead")
				}
				continue
			}
			if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
				return result.Error
			}
			for _, statement := range strings.Split(string(data), ";") {
				if strings.TrimSpace(statement) != "" {
					if err := db.Exec(statement).Error; err != nil {
						return fmt.Errorf("migration %d failed", version)
					}
				}
			}
			if err := db.Create(&SchemaMigration{Version: version, Checksum: checksum, AppliedAt: time.Now().UTC()}).Error; err != nil {
				return err
			}
		}
		fingerprint := secret.Hash(hex.EncodeToString(key))
		var record struct{ Value string }
		if err := db.Table("panel_meta").Where("name = ?", "master_key_fingerprint").Take(&record).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return db.Table("panel_meta").Create(map[string]any{"name": "master_key_fingerprint", "value": fingerprint}).Error
		} else if err != nil {
			return err
		}
		if record.Value != fingerprint {
			return errors.New("PANEL_MASTER_KEY does not match this database; restore the original key")
		}
		return nil
	})
}

func (s *Store) Bootstrap(name, password string) error {
	var count int64
	if err := s.DB.Model(&Admin{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if strings.TrimSpace(name) == "" || len(name) > 64 || len(password) < 12 || len(password) > 72 {
		return errors.New("first startup requires PANEL_ADMIN_NAME and a 12–72 byte PANEL_ADMIN_PASSWORD")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	err = s.DB.Create(&Admin{Name: name, PasswordHash: string(hash), SessionVersion: 1}).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil
	}
	return err
}

func AuditTx(db *gorm.DB, admin uint64, action, resource, ip string) error {
	return db.Create(&Audit{AdminID: admin, Action: action, Resource: resource, IP: ip}).Error
}

func (s *Store) SaveNode(ctx context.Context, node *Node, actor uint64, ip string) error {
	if node.TrafficResetDay < 0 || node.TrafficResetDay > 31 {
		return commerceError("节点流量重置日须为 0–31，0 表示关闭")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		action := "node.create"
		rateChanged := true
		if node.ID != 0 {
			action = "node.update"
			var old Node
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, "id = ? AND deleted_at IS NULL", node.ID).Error; err != nil {
				return err
			}
			rateChanged = old.RateMillis != node.RateMillis
			node.TrafficCycleStartedAt, node.NextTrafficResetAt, node.LastTrafficResetAt = old.TrafficCycleStartedAt, old.NextTrafficResetAt, old.LastTrafficResetAt
			if node.TrafficResetDay != old.TrafficResetDay {
				node.NextTrafficResetAt = nil
				if node.TrafficResetDay > 0 {
					next := NextNodeReset(time.Now().UTC(), node.TrafficResetDay)
					node.NextTrafficResetAt = &next
				}
			}
			node.CreatedAt = old.CreatedAt
			node.Upload, node.Download = old.Upload, old.Download
			node.LastSeenAt, node.LastSeenIP = old.LastSeenAt, old.LastSeenIP
			node.APIKeyHash, node.KeyCipher = old.APIKeyHash, old.KeyCipher
		}
		if node.ID == 0 && node.TrafficResetDay > 0 {
			now := time.Now().UTC()
			next := NextNodeReset(now, node.TrafficResetDay)
			node.NextTrafficResetAt = &next
			node.TrafficCycleStartedAt = &now
		}
		if err := tx.Save(node).Error; err != nil {
			return err
		}
		if err := snapshotNodeBaseRate(tx, *node, rateChanged, actor); err != nil {
			return err
		}
		if node.CertificateID == 0 {
			if err := tx.Where("node_id = ?", node.ID).Delete(&NodeCertificate{}).Error; err != nil {
				return err
			}
		} else {
			var profile Certificate
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&profile, node.CertificateID).Error; err != nil {
				return err
			}
			var current NodeCertificate
			result := tx.First(&current, "node_id = ?", node.ID)
			if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
				return result.Error
			}
			if current.CertificateID != node.CertificateID {
				if err := tx.Save(&NodeCertificate{NodeID: node.ID, CertificateID: node.CertificateID, Status: "waiting"}).Error; err != nil {
					return err
				}
			}
		}
		return AuditTx(tx, actor, action, fmt.Sprint(node.ID), ip)
	})
}

func (s *Store) SaveUser(ctx context.Context, user *User, nodeIDs []uint64, actor uint64, ip string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		action := "user.create"
		if user.ID != 0 {
			action = "user.update"
			var old User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, "id = ? AND deleted_at IS NULL", user.ID).Error; err != nil {
				return err
			}
			user.CreatedAt = old.CreatedAt
			user.Upload, user.Download = old.Upload, old.Download
			user.CredentialsCipher = old.CredentialsCipher
			user.NotificationTrafficEpoch = old.NotificationTrafficEpoch
		}
		if len(nodeIDs) > 0 {
			var count int64
			if err := tx.Model(&Node{}).Where("id IN ? AND deleted_at IS NULL", nodeIDs).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(nodeIDs)) {
				return errors.New("invalid assigned node")
			}
		}
		if err := tx.Save(user).Error; err != nil {
			return err
		}
		if err := tx.Model(&NodeUser{}).Where("user_id = ?", user.ID).Update("enabled", false).Error; err != nil {
			return err
		}
		for _, id := range nodeIDs {
			if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{"enabled": true})}).Create(&NodeUser{NodeID: id, UserID: user.ID, Enabled: true}).Error; err != nil {
				return err
			}
		}
		return AuditTx(tx, actor, action, fmt.Sprint(user.ID), ip)
	})
}

func (s *Store) EligibleUsers(ctx context.Context, nodeID uint64) ([]User, error) {
	users := make([]User, 0)
	// Apply the same node policy even when called outside the HTTP compatibility API.
	var node Node
	if err := s.DB.WithContext(ctx).First(&node, nodeID).Error; err != nil {
		return nil, err
	}
	if node.AccessState() != AccessAvailable {
		return users, nil
	}
	err := s.DB.WithContext(ctx).Table("users").Select("users.*").
		Joins("JOIN node_users ON node_users.user_id = users.id").
		Where("node_users.node_id = ? AND node_users.enabled = ?", nodeID, true).
		Scopes(eligibleUserScope(time.Now())).Order("users.id ASC").Find(&users).Error
	return users, err
}

// ApplyTraffic accounts raw bytes once per request in a transaction. The legacy
// API has no batch identity: retry after an ambiguous response can count twice.
func (s *Store) ApplyTraffic(ctx context.Context, nodeID uint64, rows []Traffic) error {
	now := time.Now().UTC()
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, rate, err := trafficPolicyTx(tx, nodeID, now)
		if err != nil {
			return err
		}
		return applyTrafficTx(tx, nodeID, rows, now, rate)
	})
}
func applyTrafficTx(tx *gorm.DB, nodeID uint64, rows []Traffic, at time.Time, rate int64) error {
	if len(rows) > 5000 {
		return errors.New("too many traffic rows")
	}
	aggregated := make(map[uint64]Traffic)
	const capBytes int64 = 1 << 40
	var totalUp, totalDown int64
	for _, row := range rows {
		if row.UserID == 0 || row.Upload < 0 || row.Download < 0 || row.Upload > capBytes || row.Download > capBytes {
			return errors.New("invalid traffic row")
		}
		v := aggregated[row.UserID]
		v.UserID = row.UserID
		v.Upload += row.Upload
		v.Download += row.Download
		if v.Upload > capBytes || v.Download > capBytes {
			return errors.New("traffic batch too large")
		}
		aggregated[row.UserID] = v
		totalUp += row.Upload
		totalDown += row.Download
		if totalUp > capBytes || totalDown > capBytes {
			return errors.New("traffic batch too large")
		}
	}
	ids := make([]uint64, 0, len(aggregated))
	for id := range aggregated {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var node Node
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&node, nodeID).Error; err != nil {
		return err
	}
	for _, id := range ids {
		var binding NodeUser
		if err := tx.First(&binding, "node_id = ? AND user_id = ?", nodeID, id).Error; err != nil {
			return errors.New("traffic references an unassigned user")
		}
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, id).Error; err != nil {
			return err
		}
		row := aggregated[id]
		carry := TrafficRemainder{NodeID: nodeID, UserID: id}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&carry).Error; err != nil {
			return err
		}
		if err := tx.First(&carry, "node_id = ? AND user_id = ?", nodeID, id).Error; err != nil {
			return err
		}
		billedUp, nextUp, err := billBytes(row.Upload, rate, carry.UploadRemainder)
		if err != nil {
			return err
		}
		billedDown, nextDown, err := billBytes(row.Download, rate, carry.DownloadRemainder)
		if err != nil {
			return err
		}
		if err := tx.Model(&carry).Updates(map[string]any{"upload_remainder": nextUp, "download_remainder": nextDown}).Error; err != nil {
			return err
		}
		const max int64 = 1<<63 - 1
		if user.Upload > max-user.Download || billedUp > max-billedDown || user.Upload+user.Download > max-billedUp-billedDown {
			return errors.New("traffic counter overflow")
		}
		if err := tx.Model(&User{}).Where("id = ?", id).Updates(map[string]any{"upload": gorm.Expr("upload + ?", billedUp), "download": gorm.Expr("download + ?", billedDown)}).Error; err != nil {
			return err
		}
		daily := DailyUsage{Day: at.UTC().Format("2006-01-02"), NodeID: nodeID, UserID: id, Upload: row.Upload, Download: row.Download, BilledUpload: billedUp, BilledDownload: billedDown, BillingComplete: true}
		if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{"upload": gorm.Expr("upload + ?", row.Upload), "download": gorm.Expr("download + ?", row.Download), "billed_upload": gorm.Expr("billed_upload + ?", billedUp), "billed_download": gorm.Expr("billed_download + ?", billedDown)})}).Create(&daily).Error; err != nil {
			return err
		}
	}
	const max int64 = 1<<63 - 1
	if node.Upload > max-node.Download || totalUp > max-totalDown || node.Upload+node.Download > max-totalUp-totalDown {
		return errors.New("traffic counter overflow")
	}
	return tx.Model(&Node{}).Where("id = ?", nodeID).Updates(map[string]any{"upload": gorm.Expr("upload + ?", totalUp), "download": gorm.Expr("download + ?", totalDown)}).Error
}
