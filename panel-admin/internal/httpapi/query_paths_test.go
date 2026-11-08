package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type queryCount struct {
	logger.Interface
	count atomic.Int64
	users atomic.Bool
}

func (q *queryCount) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	q.count.Add(1)
	text, _ := sql()
	if strings.Contains(text, "FROM `users`") || strings.Contains(text, "JOIN node_users") {
		q.users.Store(true)
	}
}

func countQueries(t *testing.T, f *subscriptionFixture) *queryCount {
	t.Helper()
	previous := f.app.Store.DB
	q := &queryCount{Interface: logger.Discard}
	f.app.Store.DB = previous.Session(&gorm.Session{Logger: q})
	t.Cleanup(func() { f.app.Store.DB = previous })
	return q
}

func reviewNode(t *testing.T, f *subscriptionFixture, name string, rate float64) uint64 {
	t.Helper()
	r := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{
		"name": name, "address": "node.example.test", "protocol": "vmess", "enabled": true, "traffic_rate": rate,
		"settings": map[string]any{"port": 443, "transport": "tcp", "security": "none"},
	}, nil), 200)
	return uint64(r["id"].(float64))
}

func TestPaymentReconciliationSkipsDisabledProvidersBeforeLimit(t *testing.T) {
	f := subscriptionApp(t)
	now := time.Now().UTC().Truncate(time.Second)
	gateway := &fakeGateway{rows: map[string]payments.Result{}}
	attempts := make([]store.PaymentAttempt, 12)
	for i := range attempts {
		provider := "alipay"
		if i >= 6 {
			provider = "cryptomus"
		}
		number := fmt.Sprintf("%032d", i+1)
		attempts[i] = store.PaymentAttempt{Number: number, Provider: provider, OrderID: uint64(i + 1), Status: "pending", Currency: "CNY",
			CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), NextCheckAt: now.Add(time.Duration(i-20) * time.Minute)}
		gateway.rows[number] = payments.Result{Status: "NOT_FOUND"}
	}
	if err := f.app.Store.DB.Create(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	f.app.Payments.Gateways = map[string]payments.Gateway{"alipay": nil, "cryptomus": gateway}
	if err := f.app.Payments.Reconcile(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	var rows []store.PaymentAttempt
	if err := f.app.Store.DB.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		want := 0
		if i >= 6 && i < 11 {
			want = 1
		}
		if row.CheckCount != want || (i < 6 && !row.NextCheckAt.Equal(attempts[i].NextCheckAt)) {
			t.Fatal("disabled provider blocked scheduling or lost its schedule", i, row.CheckCount)
		}
	}
	// Re-enabling a gateway resumes its preserved due records.
	f.app.Payments.Gateways = map[string]payments.Gateway{"alipay": gateway}
	if err := f.app.Payments.Reconcile(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	var claimed int64
	if err := f.app.Store.DB.Model(&store.PaymentAttempt{}).Where("provider='alipay' AND check_count=1").Count(&claimed).Error; err != nil || claimed != 5 {
		t.Fatal("re-enabled provider did not resume", claimed, err)
	}
	q := countQueries(t, f)
	f.app.Payments.Gateways = nil
	if err := f.app.Payments.Reconcile(context.Background(), now); err != nil || q.count.Load() != 0 {
		t.Fatal("disabled reconciliation touched storage", err, q.count.Load())
	}
}

func TestNodeListQueryBudgetAndOnDemandRevisions(t *testing.T) {
	f := subscriptionApp(t)
	ids := make([]uint64, 20)
	for i := range ids {
		ids[i] = reviewNode(t, f, fmt.Sprintf("Review-%02d", i), 1)
	}
	user := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Review user", "enabled": true, "node_ids": ids}, nil), 200)
	uid := uint64(user["id"].(float64))
	var original store.User
	if err := f.app.Store.DB.First(&original, uid).Error; err != nil {
		t.Fatal(err)
	}
	savedCipher := append([]byte(nil), original.CredentialsCipher...)
	path := fmt.Sprintf("/api/admin/nodes/%d", ids[0])
	detail := responseMap(t, f.request("GET", path, nil, nil), 200)
	want := detail["node"].(map[string]any)["desired_users_revision"]
	runtime := store.NodeRuntime{NodeID: ids[0], LastSeenAt: time.Now().UTC(), State: "running", ListenerReady: true, ReportInterval: 60}
	if err := f.app.Store.DB.Create(&runtime).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.DB.Model(&original).Update("credentials_cipher", []byte("invalid ciphertext")).Error; err != nil {
		t.Fatal(err)
	}
	q := countQueries(t, f)
	responseMap(t, f.request("GET", "/api/admin/nodes?q=Review-00", nil, nil), 200)
	one := q.count.Swap(0)
	list := responseMap(t, f.request("GET", "/api/admin/nodes?page_size=100", nil, nil), 200)
	many := q.count.Load()
	if many != one || q.users.Load() || len(list["items"].([]any)) != 20 {
		t.Fatal("list queries grew with node/user count", one, many, q.users.Load())
	}
	for _, item := range list["items"].([]any) {
		if _, ok := item.(map[string]any)["desired_users_revision"]; ok {
			t.Fatal("list computed an on-demand revision")
		}
	}
	responseMap(t, f.request("GET", path+"/runtime", nil, nil), 503)
	if err := f.app.Store.DB.Model(&original).Update("credentials_cipher", savedCipher).Error; err != nil {
		t.Fatal(err)
	}
	resolved := responseMap(t, f.request("GET", path+"/runtime", nil, nil), 200)
	if resolved["desired_users_revision"] != want || resolved["online"] != true || resolved["api_key"] != nil {
		t.Fatal("runtime details changed the revision or exposed a key")
	}
	responseMap(t, (portalClient{f: f}).request("GET", path+"/runtime", nil, nil), 401)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.app.nodeView(ctx, store.Node{ID: ids[0]}); !errors.Is(err, context.Canceled) {
		t.Fatal("detail query ignored cancellation", err)
	}
	t.Logf("node list SQL count: 1 node=%d, 20 nodes=%d (including authentication)", one, many)
}

func TestBatchedTrafficQueriesRollbackAndConcurrentNodes(t *testing.T) {
	f := subscriptionApp(t)
	ctx := context.Background()
	nid := reviewNode(t, f, "Batched accounting", 1.5)
	users := make([]store.User, 501)
	for i := range users {
		users[i] = store.User{Name: fmt.Sprint(i), Enabled: true, CredentialsCipher: []byte("not read by accounting")}
	}
	if err := f.app.Store.DB.CreateInBatches(&users, 500).Error; err != nil {
		t.Fatal(err)
	}
	bindings := make([]store.NodeUser, len(users))
	for i, u := range users {
		bindings[i] = store.NodeUser{NodeID: nid, UserID: u.ID, Enabled: i != 0}
	}
	if err := f.app.Store.DB.CreateInBatches(&bindings, 500).Error; err != nil {
		t.Fatal(err)
	}
	rows := make([]store.Traffic, 500)
	for i := range rows {
		rows[i] = store.Traffic{UserID: users[499-i].ID, Upload: 1, Download: 1}
	}
	q := countQueries(t, f)
	batchID := "11111111-1111-4111-8111-111111111111"
	if err := f.app.Store.ApplyTrafficBatch(ctx, nid, batchID, rows); err != nil {
		t.Fatal(err)
	}
	queries := q.count.Load()
	if queries > 20 {
		t.Fatal("500-user batch regressed to per-user SQL", queries)
	}
	t.Logf("500-user traffic batch SQL count: %d", queries)
	if err := f.app.Store.ApplyTraffic(ctx, nid, rows); err != nil {
		t.Fatal(err)
	}
	assertFirst := func(upload int64) {
		t.Helper()
		var u store.User
		if err := f.app.Store.DB.First(&u, users[0].ID).Error; err != nil || u.Upload != upload || u.Download != upload {
			t.Fatal("billed balance differs", u.Upload, u.Download, upload, err)
		}
	}
	assertFirst(3) // Two one-byte samples at 1.5x, with fractional carry.
	// A failure after remainder and balance writes must roll back all effects.
	if err := f.app.Store.DB.Exec("CREATE TRIGGER reject_usage BEFORE INSERT ON daily_usage FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='injected daily failure'").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.ApplyTrafficBatch(ctx, nid, "22222222-2222-4222-8222-222222222222", rows); err == nil {
		t.Fatal("injected storage failure was ignored")
	}
	if err := f.app.Store.DB.Exec("DROP TRIGGER reject_usage").Error; err != nil {
		t.Fatal(err)
	}
	assertFirst(3)
	var carry store.TrafficRemainder
	if err := f.app.Store.DB.First(&carry, "node_id=? AND user_id=?", nid, users[0].ID).Error; err != nil || carry.UploadRemainder != 0 || carry.DownloadRemainder != 0 {
		t.Fatal("failed batch changed rounding carry", carry, err)
	}
	var receiptCount int64
	f.app.Store.DB.Model(&store.TrafficReceipt{}).Count(&receiptCount)
	if receiptCount != 1 {
		t.Fatal("failed batch left a receipt", receiptCount)
	}
	// The legacy limit spans multiple SQL chunks; a later overflow cannot leave
	// earlier users charged, and duplicate UID rows are aggregated before billing.
	all := append(append([]store.Traffic(nil), rows...), store.Traffic{UserID: users[500].ID, Upload: 1, Download: 1})
	if err := f.app.Store.DB.Model(&users[500]).Update("upload", int64(math.MaxInt64)).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.ApplyTraffic(ctx, nid, all); err == nil {
		t.Fatal("late user overflow accepted")
	}
	assertFirst(3)
	f.app.Store.DB.Model(&users[500]).Update("upload", 0)
	if err := f.app.Store.ApplyTraffic(ctx, nid, all); err != nil {
		t.Fatal(err)
	}
	assertFirst(5)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- f.app.Store.ApplyTrafficBatch(ctx, nid, batchID, rows) }()
	}
	wg.Wait()
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	assertFirst(5)
	other := reviewNode(t, f, "Concurrent accounting", 1)
	if err := f.app.Store.DB.Create(&[]store.NodeUser{{NodeID: other, UserID: users[0].ID, Enabled: true}, {NodeID: other, UserID: users[1].ID, Enabled: true}}).Error; err != nil {
		t.Fatal(err)
	}
	for i, node := range []uint64{nid, other} {
		wg.Add(1)
		go func(i int, node uint64) {
			defer wg.Done()
			pair := []store.Traffic{{UserID: users[i].ID, Upload: 1, Download: 1}, {UserID: users[1-i].ID, Upload: 1, Download: 1}}
			errs <- f.app.Store.ApplyTrafficBatch(ctx, node, fmt.Sprintf("%08d-3333-4333-8333-333333333333", i), pair)
		}(i, node)
	}
	wg.Wait()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	assertFirst(7)
	var totals struct{ Upload, Download, BilledUpload int64 }
	if err := f.app.Store.DB.Model(&store.DailyUsage{}).Select("SUM(upload) AS upload,SUM(download) AS download,SUM(billed_upload) AS billed_upload").Scan(&totals).Error; err != nil || totals.Upload != 1505 || totals.Download != 1505 || totals.BilledUpload != 2506 {
		t.Fatal("daily accounting differs", totals, err)
	}
}
