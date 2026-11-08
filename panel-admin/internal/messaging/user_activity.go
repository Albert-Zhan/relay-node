package messaging

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/redis/go-redis/v9"
)

func botLabel(value string) string {
	r := []rune(strings.Join(strings.Fields(value), " "))
	if len(r) > 80 {
		r = r[:80]
	}
	return string(r)
}
func (m *Manager) privateActivity(ctx context.Context, command string, user store.User, now time.Time) (string, error) {
	base := m.Config.PublicURL + "/user"
	switch command {
	case "logins", "sessions":
		rows, err := m.Store.UserLoginHistory(ctx, user.ID, 5)
		if err != nil {
			return "", err
		}
		text := "最近成功登录记录（最多 5 条）"
		for _, r := range rows {
			state := "有效会话"
			if r.RevokedAt != nil {
				state = "已撤销"
			} else if !r.ExpiresAt.After(now) {
				state = "已过期"
			}
			text += fmt.Sprintf("\n%s｜%s｜%s", r.CreatedAt.UTC().Format("01-02 15:04 UTC"), botLabel(r.IP), state)
		}
		if len(rows) == 0 {
			text += "\n暂无记录"
		}
		return text + "\n会话管理：" + base + "#/security", nil
	case "subhistory", "subscription_history":
		rows, _, err := m.Store.SubscriptionHistory(ctx, user.ID, 1, 5)
		if err != nil {
			return "", err
		}
		text := "最近订阅更新记录（最多 5 条）"
		for _, r := range rows {
			text += fmt.Sprintf("\n%s｜%s / %s｜HTTP %d｜%s", r.CreatedAt.UTC().Format("01-02 15:04 UTC"), botLabel(r.Client), botLabel(r.Format), r.Status, botLabel(r.IP))
		}
		if len(rows) == 0 {
			text += "\n暂无持久化记录"
		}
		return text + "\n长期历史：" + base + "#/activity", nil
	case "usage", "daily":
		day := now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
		d, err := m.Store.UsageDay(ctx, user.ID, day)
		if err != nil {
			return "", err
		}
		return store.UsageReportBody(d, user) + "\n用量详情：" + base + "#/status", nil
	case "audit":
		var rows []store.DetectionLog
		if err := m.Store.DB.WithContext(ctx).Where("user_id=?", user.ID).Order("id DESC").Limit(5).Find(&rows).Error; err != nil {
			return "", err
		}
		text := "本人最近审计命中（最多 5 条）"
		for _, r := range rows {
			action := "记录"
			if r.Action == "block" {
				action = "阻断"
			}
			text += fmt.Sprintf("\n%s｜%s｜%s × %d\n%s", r.LastSeen.UTC().Format("01-02 15:04 UTC"), botLabel(r.RuleName), action, r.Count, botLabel(r.Destination))
		}
		if len(rows) == 0 {
			text += "\n暂无记录"
		}
		return text + "\n规则与历史：" + base + "#/activity", nil
	}
	nodes := []store.Node{}
	if err := m.Store.DB.WithContext(ctx).Model(&store.Node{}).Select("nodes.id,nodes.name,nodes.enabled,nodes.traffic_limit,nodes.upload,nodes.download").Joins("JOIN node_users b ON b.node_id=nodes.id").Where("b.user_id=? AND b.enabled=TRUE AND nodes.deleted_at IS NULL", user.ID).Order("nodes.id").Limit(1000).Find(&nodes).Error; err != nil {
		return "", err
	}
	if command == "rates" {
		text := "当前节点计费倍率（最多 10 个）"
		for _, n := range nodes[:min(len(nodes), 10)] {
			p, err := m.Store.NodeBillingPolicy(ctx, n.ID)
			if err != nil {
				return "", err
			}
			rate, err := p.RateAt(now)
			if err != nil {
				return "", err
			}
			text += fmt.Sprintf("\n%s｜%.3f×｜%s", botLabel(n.Name), float64(rate)/1000, p.Timezone)
		}
		if len(nodes) == 0 {
			text += "\n暂无分配节点"
		}
		return text + "\n时段与倍率曲线：" + base + "#/status", nil
	}
	if command == "status" {
		text := "节点运行状态（最多 10 个）"
		for _, n := range nodes[:min(len(nodes), 10)] {
			var r store.NodeRuntime
			err := m.Store.DB.WithContext(ctx).Where("node_id=?", n.ID).Find(&r).Error
			if err != nil {
				return "", err
			}
			state := "尚未上报"
			if !r.LastSeenAt.IsZero() {
				state = "上报过期"
				if now.Sub(r.LastSeenAt) <= time.Duration(max(180, r.ReportInterval*3))*time.Second {
					state = "监听未就绪"
					if r.ListenerReady && (r.State == "running" || r.State == "degraded") {
						state = "监听在线"
					}
				}
			}
			if n.AccessState() != store.AccessAvailable {
				state = "节点不可准入"
			}
			text += "\n" + botLabel(n.Name) + "｜" + state
		}
		if len(nodes) == 0 {
			text += "\n暂无分配节点"
		}
		return text + "\n状态依据节点上报，不代表公网探测。\n" + base + "#/status", nil
	}
	known := map[uint64]string{}
	for _, n := range nodes {
		known[n.ID] = n.Name
	}
	values, err := m.Redis.ZRevRangeByScoreWithScores(ctx, fmt.Sprintf("%s:online-user:%d", m.Config.RedisPrefix, user.ID), &redis.ZRangeBy{Min: "(" + strconv.FormatInt(now.Unix()-180, 10), Max: strconv.FormatInt(now.Unix()+60, 10), Count: 501}).Result()
	if err != nil {
		return "", err
	}
	text := "最近 180 秒在线连接快照（最多 10 条）"
	count := 0
	for _, v := range values {
		parts := strings.SplitN(fmt.Sprint(v.Member), "/", 3)
		if len(parts) != 3 {
			continue
		}
		node, _ := strconv.ParseUint(parts[0], 10, 64)
		owner, _ := strconv.ParseUint(parts[1], 10, 64)
		if owner != user.ID || known[node] == "" {
			continue
		}
		ip, err := netip.ParseAddr(parts[2])
		if err != nil {
			continue
		}
		text += fmt.Sprintf("\n%s｜%s｜%s", botLabel(known[node]), ip.String(), time.Unix(int64(v.Score), 0).UTC().Format("15:04:05 UTC"))
		count++
		if count == 10 {
			break
		}
	}
	if count == 0 {
		text += "\n暂无近期连接"
	}
	return text + "\n连接数不等于设备数。\n" + base + "#/status", nil
}
