package store

import (
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const trafficSQLBatch = 500

// The caller holds the node row lock. Lock all referenced users in ascending
// primary-key order before updating shared balances or node-specific remainders.
func applyTrafficTx(tx *gorm.DB, node Node, rows []Traffic, at time.Time, rate int64) error {
	if len(rows) > 5000 {
		return errors.New("too many traffic rows")
	}
	aggregated := make(map[uint64]Traffic, len(rows))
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
	const max int64 = 1<<63 - 1
	if node.Upload > max-node.Download || totalUp > max-totalDown || node.Upload+node.Download > max-totalUp-totalDown {
		return errors.New("traffic counter overflow")
	}
	ids := make([]uint64, 0, len(aggregated))
	for id := range aggregated {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	type balance struct {
		ID               uint64
		Upload, Download int64
	}
	users := make(map[uint64]balance, len(ids))
	carries := make(map[uint64]TrafficRemainder, len(ids))
	for start := 0; start < len(ids); start += trafficSQLBatch {
		chunk := ids[start:min(start+trafficSQLBatch, len(ids))]
		var bindings []uint64
		// Disabled bindings still authorize final bytes from an old connection.
		if err := tx.Model(&NodeUser{}).Where("node_id = ? AND user_id IN ?", node.ID, chunk).Pluck("user_id", &bindings).Error; err != nil {
			return err
		}
		if len(bindings) != len(chunk) {
			return errors.New("traffic references an unassigned user")
		}
		var balances []balance
		if err := tx.Model(&User{}).Select("id,upload,download").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id IN ?", chunk).Order("id ASC").Find(&balances).Error; err != nil {
			return err
		}
		if len(balances) != len(chunk) {
			return gorm.ErrRecordNotFound
		}
		for _, u := range balances {
			users[u.ID] = u
		}
		var existing []TrafficRemainder
		if err := tx.Where("node_id = ? AND user_id IN ?", node.ID, chunk).Find(&existing).Error; err != nil {
			return err
		}
		for _, carry := range existing {
			carries[carry.UserID] = carry
		}
	}
	remainders := make([]TrafficRemainder, 0, len(ids))
	daily := make([]DailyUsage, 0, len(ids))
	billed := make(map[uint64]Traffic, len(ids))
	for _, id := range ids {
		row, user, carry := aggregated[id], users[id], carries[id]
		up, nextUp, err := billBytes(row.Upload, rate, carry.UploadRemainder)
		if err != nil {
			return err
		}
		down, nextDown, err := billBytes(row.Download, rate, carry.DownloadRemainder)
		if err != nil {
			return err
		}
		if user.Upload > max-user.Download || up > max-down || user.Upload+user.Download > max-up-down {
			return errors.New("traffic counter overflow")
		}
		billed[id] = Traffic{UserID: id, Upload: up, Download: down}
		remainders = append(remainders, TrafficRemainder{NodeID: node.ID, UserID: id, UploadRemainder: nextUp, DownloadRemainder: nextDown})
		daily = append(daily, DailyUsage{Day: at.UTC().Format(time.DateOnly), NodeID: node.ID, UserID: id,
			Upload: row.Upload, Download: row.Download, BilledUpload: up, BilledDownload: down, BillingComplete: true})
	}
	for start := 0; start < len(ids); start += trafficSQLBatch {
		end := min(start+trafficSQLBatch, len(ids))
		chunk := ids[start:end]
		if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"upload_remainder", "download_remainder"})}).
			Create(remainders[start:end]).Error; err != nil {
			return err
		}
		// Parameterized CASE expressions update only already locked, existing users.
		var up, down strings.Builder
		up.WriteString("upload + CASE id")
		down.WriteString("download + CASE id")
		upArgs, downArgs := make([]any, 0, len(chunk)*2), make([]any, 0, len(chunk)*2)
		for _, id := range chunk {
			up.WriteString(" WHEN ? THEN ?")
			down.WriteString(" WHEN ? THEN ?")
			upArgs = append(upArgs, id, billed[id].Upload)
			downArgs = append(downArgs, id, billed[id].Download)
		}
		up.WriteString(" ELSE 0 END")
		down.WriteString(" ELSE 0 END")
		if err := tx.Model(&User{}).Where("id IN ?", chunk).Updates(map[string]any{
			"upload": gorm.Expr(up.String(), upArgs...), "download": gorm.Expr(down.String(), downArgs...),
		}).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{
			"upload": gorm.Expr("upload + VALUES(upload)"), "download": gorm.Expr("download + VALUES(download)"),
			"billed_upload": gorm.Expr("billed_upload + VALUES(billed_upload)"), "billed_download": gorm.Expr("billed_download + VALUES(billed_download)"),
		})}).Create(daily[start:end]).Error; err != nil {
			return err
		}
	}
	return tx.Model(&Node{}).Where("id = ?", node.ID).Updates(map[string]any{
		"upload": gorm.Expr("upload + ?", totalUp), "download": gorm.Expr("download + ?", totalDown),
	}).Error
}
