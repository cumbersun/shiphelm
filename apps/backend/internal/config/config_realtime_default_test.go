package config

import "testing"

// RealtimeSSEEnabled 缺省必须是 false（fail-closed）。
//
// 2026-09-16 生产 P0：这条通道能不能用取决于外层网关有没有给 /api/realtime/
// 放行流式响应——那是进程之外的环境配置，代码无从确认。此前缺省即开启，
// 于是在网关尚未放行的环境里自动上线，连接卡在"既不成功也不失败"，
// 长期占着连接名额，最终把同域名下的正常接口一起饿死。
//
// 这条用例挡的是"有人觉得默认开着更方便"而把它改回去。要改回 true，
// 先确认每个环境的网关都已放行（判据：curl -N 打这条流能立刻收到首帧）。
func TestRealtimeSSEDefaultsToDisabled(t *testing.T) {
	var zero Config
	if zero.RealtimeSSEEnabled() {
		t.Fatal("缺省必须是关闭：依赖外部网关配置才能成立的功能，不该在没人显式开启时自己上线")
	}
	var nilCfg *Config
	if nilCfg.RealtimeSSEEnabled() {
		t.Fatal("nil 配置也必须是关闭")
	}
	on := true
	zero.Realtime.SSE.Enabled = &on
	if !zero.RealtimeSSEEnabled() {
		t.Fatal("显式配 true 就该开启")
	}
}
