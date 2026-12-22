package handler

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 路由冲突守卫。
//
// 2026-09-15 实测踩到：go-zero 的路由把**一个路径段整体**当成参数，
// 段里的冒号后缀不参与匹配。于是
//
//	POST /api/user-webhooks/:id:resume
//	POST /api/user-webhooks/:id:test
//	POST /api/user-webhooks/:id:rotate-secret
//
// 在它眼里是同一条路由，三条注册互相覆盖：实测 POST …:test 返回的是 webhook 本体，
// POST …:resume 反而返回投递记录，而且**不报任何错**，只能靠肉眼看返回体发现。
//
// 注意不是"冒号后缀一律不能用"——仓库里 /api/agent/reviews/:workItemId:act 这类
// 各自前缀下只有一条，没有兄弟冲突，工作正常。真正的缺陷是**两条路由归一化后撞在一起**，
// 所以这条测试只抓冲突，不抓写法，免得误伤既有路由。

var routeLineRe = regexp.MustCompile(`Method:\s*http\.Method(\w+),\s*Path:\s*"([^"]+)"`)

// normalizeRoutePath 按 go-zero 的匹配语义归一化：
// 以 ":" 开头的整段都当通配（段内的冒号后缀不参与匹配）。
func normalizeRoutePath(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, ":") {
			segments[i] = "*"
		}
	}
	return strings.Join(segments, "/")
}

func TestRegisteredRoutesDoNotCollide(t *testing.T) {
	source, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatalf("读取 routes.go 失败：%v", err)
	}
	seen := map[string][]string{}
	for _, match := range routeLineRe.FindAllStringSubmatch(string(source), -1) {
		method, path := strings.ToUpper(match[1]), match[2]
		key := method + " " + normalizeRoutePath(path)
		seen[key] = append(seen[key], path)
	}
	var collisions []string
	for key, paths := range seen {
		if len(paths) < 2 {
			continue
		}
		// 完全相同的字面量重复登记不在本测试范围（那是另一类问题）。
		distinct := map[string]struct{}{}
		for _, p := range paths {
			distinct[p] = struct{}{}
		}
		if len(distinct) < 2 {
			continue
		}
		unique := make([]string, 0, len(distinct))
		for p := range distinct {
			unique = append(unique, p)
		}
		sort.Strings(unique)
		collisions = append(collisions, fmt.Sprintf("%s  ←  %s", key, strings.Join(unique, " , ")))
	}
	if len(collisions) > 0 {
		sort.Strings(collisions)
		t.Fatalf("这些路由归一化后撞成同一条，go-zero 只会命中其中一个且不报错，"+
			"请改成各自独立的路径段（如 /:id/test 而不是 /:id:test）：\n%s",
			strings.Join(collisions, "\n"))
	}
}

// TestUserWebhookActionRoutesAreDistinct 三个动作路由必须在位且各自独立。
func TestUserWebhookActionRoutesAreDistinct(t *testing.T) {
	source, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatalf("读取 routes.go 失败：%v", err)
	}
	text := string(source)
	for _, want := range []string{
		`"/api/user-webhooks/:id/resume"`,
		`"/api/user-webhooks/:id/test"`,
		`"/api/user-webhooks/:id/rotate-secret"`,
		`"/api/user-webhooks/:id/deliveries"`,
		`"/api/user-webhooks/:id/deliveries/:deliveryId/replay"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("缺少路由 %s——动作路径改动后前端调用会 404", want)
		}
	}
}
