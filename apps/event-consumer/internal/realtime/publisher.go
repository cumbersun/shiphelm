// Package realtime 把已经写进 nexus_outbox 的事件**多投递一份**到 Redis，
// 供 backend 的 SSE 端点扇出给正在看页面的浏览器（REQ-3774 子需求 C-3）。
//
// 三条设计红线：
//
//  1. **不新造事件**。事件的唯一真相仍是 outbox，这里只是多一个投递目标。
//     哪些变更算事件、事件叫什么名字，全部由既有 topology 决定。
//  2. **只推信号，不推数据**。载荷只有"什么对象变了"，浏览器收到后自己去重新拉。
//     推数据要在这条链路上再实现一遍权限投影，等于把授权面复制一份。
//  3. **绝不能拖累 outbox 管道**。Redis 挂了、没配、慢了，事件消费必须照常跑完。
//     所以发布是尽力而为：不返回错误、不阻塞调用方、失败只记日志。
package realtime

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// ChannelPrefix 是频道名前缀，与 backend 侧的 PSUBSCRIBE 模式必须一致。
// 频道形如 codrive:rt:<objectType>:<objectID>。
const ChannelPrefix = "codrive:rt:"

// publishTimeout 单次发布的最长等待。超时即放弃——晚到的实时信号没有价值，
// 而卡住消费协程会让整条事件管道跟着停。
const publishTimeout = 2 * time.Second

// Signal 是投递给浏览器的那一帧。刻意不含业务字段。
type Signal struct {
	Event      string `json:"event"`
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	ChangedAt  string `json:"changed_at"`
	// Source 区分这次变更来自 Agent 还是人工。前端不据此改行为，
	// 但排查"页面没刷新"时，第一个要问的就是这条信号到底来没来、谁发的。
	Source string `json:"source"`
}

// Publisher 是本包对外的唯一入口。nil 值可用，表示"未启用"。
//
// 客户端类型用 redis.UniversalClient 而不是 *redis.Client：单机与集群是两个不同的
// 实现，两者都满足这个接口，构造时按 Type 选一个，下游代码不必分叉。
type Publisher struct {
	client   redis.UniversalClient
	failures atomic.Int64
}

// Config 是实时信号投递的配置。Enabled=false 或 Addr 为空都表示关闭。
//
// Type/TLS 两个字段是 2026-09-14 发 pre 时补的：pre 与 prod 的 Redis 是
// AWS ElastiCache 集群（Type=cluster、Tls=true），而最初只按 test 的形态
// （单机、无 TLS）写了客户端，直接上去连不上——集群的配置端点会回 MOVED
// 重定向，单机客户端不处理；TLS 握手也会直接失败。
// 字段留空时的行为与补这两个字段之前完全一致（单机、不启用 TLS）。
type Config struct {
	Enabled bool   `yaml:"enabled"`
	Addr    string `yaml:"addr"`
	User    string `yaml:"user"`
	Pass    string `yaml:"pass"`
	DB      int    `yaml:"db"`
	// Type 取 node（默认）或 cluster，与该环境既有 Redis 配置的 Type 取同一个值。
	Type string `yaml:"type"`
	// TLS 与该环境既有 Redis 配置的 Tls 取同一个值。
	TLS bool `yaml:"tls"`
}

// ClusterType 是 Config.Type 表示"集群"的取值，与 go-zero 的 redis.ClusterType 一致。
const ClusterType = "cluster"

// IsCluster 报告是否按集群模式连接。取值大小写不敏感，留空按单机。
func (c Config) IsCluster() bool {
	return strings.EqualFold(strings.TrimSpace(c.Type), ClusterType)
}

// Addrs 把 Addr 拆成地址列表。集群可以写多个种子节点，用逗号分隔；
// 单机只取第一个。空白项会被丢掉，避免配置里多写一个逗号就连到空地址。
func (c Config) Addrs() []string {
	parts := strings.Split(c.Addr, ",")
	addrs := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			addrs = append(addrs, trimmed)
		}
	}
	return addrs
}

// tlsConfig 与 go-zero 的 getClient/getCluster 保持同一套做法：启用 TLS 时
// 不校验服务端证书。托管 Redis（ElastiCache 等）的证书域名与连接用的配置端点
// 常常对不上，校验会直接连不上；这与本仓既有 Redis 连接的口径一致，不在本次
// 修复里单独收紧。
func (c Config) tlsConfig() *tls.Config {
	if !c.TLS {
		return nil
	}
	return &tls.Config{InsecureSkipVerify: true}
}

// New 按配置构造发布器。关闭或配置不全时返回 nil——调用方对 nil 是安全的。
func New(cfg Config) *Publisher {
	addrs := cfg.Addrs()
	if !cfg.Enabled || len(addrs) == 0 {
		log.Printf("[realtime] publisher disabled (enabled=%v addr=%q)", cfg.Enabled, cfg.Addr)
		return nil
	}
	var client redis.UniversalClient
	if cfg.IsCluster() {
		// 集群下不设 DB：Redis Cluster 只有 0 号库，给了别的值连接会被拒。
		client = redis.NewClusterClient(&redis.ClusterOptions{
			Addrs:     addrs,
			Username:  strings.TrimSpace(cfg.User),
			Password:  cfg.Pass,
			TLSConfig: cfg.tlsConfig(),
		})
	} else {
		client = redis.NewClient(&redis.Options{
			Addr:      addrs[0],
			Username:  strings.TrimSpace(cfg.User),
			Password:  cfg.Pass,
			DB:        cfg.DB,
			TLSConfig: cfg.tlsConfig(),
		})
	}
	log.Printf("[realtime] publisher enabled (addr=%s type=%s tls=%v db=%d)",
		cfg.Addr, strings.ToLower(strings.TrimSpace(cfg.Type)), cfg.TLS, cfg.DB)
	return &Publisher{client: client}
}

// Publish 投递一条对象变更信号。永远不返回错误：这条链路的失败不该冒泡到事件消费。
func (p *Publisher) Publish(ctx context.Context, signal Signal) {
	if p == nil || p.client == nil {
		return
	}
	objectType := strings.TrimSpace(signal.ObjectType)
	objectID := strings.TrimSpace(signal.ObjectID)
	if objectType == "" || objectID == "" {
		return
	}
	signal.ObjectType, signal.ObjectID = objectType, objectID
	if strings.TrimSpace(signal.ChangedAt) == "" {
		signal.ChangedAt = time.Now().UTC().Format(time.RFC3339)
	}
	frame, err := json.Marshal(signal)
	if err != nil {
		return
	}
	// 用独立超时而不是调用方的 ctx：调用方的 ctx 可能已经因为别的原因在收尾，
	// 但这一帧本身值得再试两秒。
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	if err := p.client.Publish(publishCtx, Channel(objectType, objectID), frame).Err(); err != nil {
		// 只在前几次与每 100 次打一条：Redis 断开时这里会被高频调用，
		// 刷屏的日志会把真正有用的错误顶掉。
		if count := p.failures.Add(1); count <= 3 || count%100 == 0 {
			log.Printf("[realtime] publish failed (%d times): %v", count, err)
		}
		return
	}
	p.failures.Store(0)
}

// Close 释放连接。nil 安全。
func (p *Publisher) Close() {
	if p == nil || p.client == nil {
		return
	}
	_ = p.client.Close()
}

// Channel 拼频道名。backend 侧按 ChannelPrefix+"*" 订阅，再从频道名反解对象。
func Channel(objectType, objectID string) string {
	return ChannelPrefix + objectType + ":" + objectID
}

// ParseChannel 从频道名反解出对象类型与 id。不是本前缀的返回 ok=false。
// 对象 id 里可能含冒号（历史遗留的复合 key），所以只在**第一个**冒号处切开。
func ParseChannel(channel string) (objectType, objectID string, ok bool) {
	if !strings.HasPrefix(channel, ChannelPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(channel, ChannelPrefix)
	objectType, objectID, found := strings.Cut(rest, ":")
	if !found || strings.TrimSpace(objectType) == "" || strings.TrimSpace(objectID) == "" {
		return "", "", false
	}
	return objectType, objectID, true
}
