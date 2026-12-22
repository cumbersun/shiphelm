package realtime

import (
	"testing"

	"github.com/redis/go-redis/v9"
)

// 频道名是两个进程之间唯一的约定。backend 侧 realtimehub.ParseChannel 必须与这里对得上，
// 两边各写一份常量，这两个用例是唯一的对账点。
func TestChannelRoundTrip(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ objectType, objectID string }{
		{objectType: "requirement", objectID: "req-1"},
		{objectType: "work_item", objectID: "wi-1"},
		// 对象 id 里含冒号也要能原样还原。
		{objectType: "artifact", objectID: "art-1:v2"},
	} {
		gotType, gotID, ok := ParseChannel(Channel(testCase.objectType, testCase.objectID))
		if !ok || gotType != testCase.objectType || gotID != testCase.objectID {
			t.Fatalf("round trip 失败：(%q,%q) -> (%q,%q,%v)",
				testCase.objectType, testCase.objectID, gotType, gotID, ok)
		}
	}
}

func TestParseChannelRejectsForeignChannels(t *testing.T) {
	t.Parallel()
	for _, channel := range []string{"", "other:rt:requirement:req-1", ChannelPrefix + "requirement", ChannelPrefix + ":req-1"} {
		if _, _, ok := ParseChannel(channel); ok {
			t.Fatalf("不该认的频道被认了：%q", channel)
		}
	}
}

// 未配置时 New 返回 nil，而 nil 上的 Publish/Close 必须是安全的——
// 这条链路的任何失败都不该冒泡到事件消费。
func TestDisabledPublisherIsSafeToUse(t *testing.T) {
	t.Parallel()
	for _, cfg := range []Config{
		{Enabled: false, Addr: "127.0.0.1:6379"},
		{Enabled: true, Addr: "   "},
	} {
		publisher := New(cfg)
		if publisher != nil {
			t.Fatalf("未启用时应当返回 nil：%+v", cfg)
		}
		publisher.Publish(t.Context(), Signal{ObjectType: "requirement", ObjectID: "req-1"})
		publisher.Close()
	}
}

// 2026-09-14 发 pre 时发现：最初只按 test 的形态（单机、无 TLS）写了客户端，
// 而 pre / prod 的 Redis 是 AWS ElastiCache 集群（Type=cluster、Tls=true），
// 直接上去连不上——集群配置端点回 MOVED 重定向单机客户端不处理，TLS 握手也会失败。
// 下面这组用例把"按配置选对客户端"钉死，并保证不配这两个字段时行为与从前一致。

func TestConfigIsClusterIsCaseInsensitiveAndDefaultsToNode(t *testing.T) {
	for _, value := range []string{"cluster", "CLUSTER", " Cluster "} {
		if !(Config{Type: value}).IsCluster() {
			t.Fatalf("Type=%q 应判定为集群", value)
		}
	}
	// 留空 / node / 其它值一律按单机——补这两个字段之前的配置不会因此改变行为。
	for _, value := range []string{"", "node", "NODE", "  "} {
		if (Config{Type: value}).IsCluster() {
			t.Fatalf("Type=%q 应判定为单机", value)
		}
	}
}

func TestConfigAddrsSplitsSeedNodesAndDropsBlanks(t *testing.T) {
	got := Config{Addr: " a:6379 , b:6379 ,, c:6379 "}.Addrs()
	if len(got) != 3 || got[0] != "a:6379" || got[1] != "b:6379" || got[2] != "c:6379" {
		t.Fatalf("种子节点应按逗号拆分并去掉空白项，得到 %#v", got)
	}
	// 单机只有一个地址时照旧。
	if single := (Config{Addr: "127.0.0.1:6379"}).Addrs(); len(single) != 1 || single[0] != "127.0.0.1:6379" {
		t.Fatalf("单机地址解析错：%#v", single)
	}
	// 全是空白 → 空列表，New 会据此判定"未配置"而返回 nil。
	if empty := (Config{Addr: " , "}).Addrs(); len(empty) != 0 {
		t.Fatalf("全空白应得到空列表，得到 %#v", empty)
	}
}

func TestConfigTLSOnlyWhenEnabled(t *testing.T) {
	if (Config{TLS: false}).tlsConfig() != nil {
		t.Fatal("未启用 TLS 时不应给 TLSConfig")
	}
	cfg := (Config{TLS: true}).tlsConfig()
	if cfg == nil || !cfg.InsecureSkipVerify {
		t.Fatalf("启用 TLS 时应给 InsecureSkipVerify 的配置（与 go-zero 同款）：%#v", cfg)
	}
}

func TestNewSelectsClusterOrSingleClientByType(t *testing.T) {
	// 只验证构造出的客户端类型，不发起真实连接（go-redis 是惰性连接的）。
	cluster := New(Config{Enabled: true, Addr: "a:6379,b:6379", Type: "cluster", TLS: true})
	if cluster == nil {
		t.Fatal("集群配置应构造出发布器")
	}
	defer cluster.Close()
	if _, ok := cluster.client.(*redis.ClusterClient); !ok {
		t.Fatalf("Type=cluster 应得到 ClusterClient，得到 %T", cluster.client)
	}

	single := New(Config{Enabled: true, Addr: "127.0.0.1:6379", DB: 3})
	if single == nil {
		t.Fatal("单机配置应构造出发布器")
	}
	defer single.Close()
	if _, ok := single.client.(*redis.Client); !ok {
		t.Fatalf("Type 留空应得到单机 Client，得到 %T", single.client)
	}
}

func TestNewStillDisabledWhenAddrBlankOrDisabled(t *testing.T) {
	if New(Config{Enabled: false, Addr: "a:6379", Type: "cluster"}) != nil {
		t.Fatal("enabled=false 必须返回 nil，集群配置也不例外")
	}
	if New(Config{Enabled: true, Addr: "  ,  "}) != nil {
		t.Fatal("地址全为空白时必须返回 nil（否则会带着空地址的客户端起来）")
	}
}
