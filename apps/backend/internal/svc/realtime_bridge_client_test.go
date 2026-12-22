package svc

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"

	goredis "github.com/redis/go-redis/v9"
)

// 2026-09-14 发 pre 时发现：SSE 桥最初写死单机客户端，而 pre / prod 的 Redis 是
// AWS ElastiCache 集群（Type=cluster、Tls=true）——集群配置端点会回 MOVED 重定向，
// 单机客户端不处理；TLS 握手也会直接失败。test 是单机无 TLS，所以没暴露。
// 这组用例钉死"按既有 Redis 配置的 Type/Tls 选客户端"，并保证旧配置行为不变。

func bridgeConfig(host, redisType string, tls bool) config.Config {
	var c config.Config
	c.Redis.Host = host
	c.Redis.Type = redisType
	c.Redis.Tls = tls
	return c
}

func TestRealtimeBridgeClientPicksClusterWhenConfigured(t *testing.T) {
	client := newRealtimeBridgeClient(bridgeConfig("clustercfg.example:6379", "cluster", true))
	if client == nil {
		t.Fatal("集群配置下应构造出客户端")
	}
	defer client.Close()
	if _, ok := client.(*goredis.ClusterClient); !ok {
		t.Fatalf("Type=cluster 应得到 ClusterClient，得到 %T", client)
	}
}

func TestRealtimeBridgeClientKeepsSingleNodeBehaviour(t *testing.T) {
	// Type 留空 = 补这两个字段之前的配置形态，必须仍然是单机客户端。
	client := newRealtimeBridgeClient(bridgeConfig("127.0.0.1:6379", "", false))
	if client == nil {
		t.Fatal("单机配置下应构造出客户端")
	}
	defer client.Close()
	if _, ok := client.(*goredis.Client); !ok {
		t.Fatalf("Type 留空应得到单机 Client，得到 %T", client)
	}
}

// Redis 未启用时必须返回**字面量 nil**。若返回"类型非空、值为 nil"的
// *goredis.Client，接口比较 != nil，StartRedisBridge 会带着一个空客户端起协程。
func TestRealtimeBridgeClientReturnsTypedNilFreeInterfaceWhenDisabled(t *testing.T) {
	client := newRealtimeBridgeClient(bridgeConfig("", "", false))
	if client != nil {
		t.Fatalf("Redis 未启用时必须返回 nil 接口，得到 %T", client)
	}
}

func TestSplitRedisAddrsHandlesSeedListAndBlanks(t *testing.T) {
	got := splitRedisAddrs(" a:6379 , b:6379 ,, c:6379 ")
	if len(got) != 3 || got[0] != "a:6379" || got[2] != "c:6379" {
		t.Fatalf("种子节点应按逗号拆分并去空白，得到 %#v", got)
	}
	if single := splitRedisAddrs("h:6379"); len(single) != 1 || single[0] != "h:6379" {
		t.Fatalf("单地址解析错：%#v", single)
	}
}
