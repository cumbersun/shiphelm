package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zerorouter "github.com/zeromicro/go-zero/rest/router"
)

// REQ-3560：complete 的路径形如 /api/agent/artifact-uploads/{uploadId}:complete。
//
// go-zero 把 ":" 之后的**整段**当参数名，所以这条路由的参数真名是 "uploadId:complete"
// （既有的 /nodes/:nodeId:complete 就是用 path:"nodeId:complete" 取的）。
// 结构体 tag 写成 path:"uploadId" 会取不到值，handler 直接以
// "upload id is required" 拒掉——而这条链路的单测都在 logic 层，
// 全都绕过了 handler 的路径解析，测不出来。2026-09-08 test 环境端到端实测才暴露。
//
// 本测试走真实 router，用畸形 body 让 handler 在**取完路径参数之后**才失败：
// 只要错误不是"id is required"，就证明路径参数确实被解析出来了。
func TestAgentArtifactUploadHandlersExtractPathParams(t *testing.T) {
	router := zerorouter.NewRouter()
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if err := router.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatalf("register %s %s: %v", route.Method, route.Path, err)
		}
	}

	tests := []struct {
		name       string
		path       string
		mustNotSay string
	}{
		{
			name:       "complete extracts uploadId from the :complete suffixed segment",
			path:       "/api/agent/artifact-uploads/11111111-1111-4111-8111-111111111111:complete",
			mustNotSay: "upload id is required",
		},
		{
			name:       "prepare extracts workItemId",
			path:       "/api/agent/work-items/22222222-2222-4222-8222-222222222222/artifact-uploads:prepare",
			mustNotSay: "work item id is required",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// 故意发不合法的 JSON：路径参数解析成功时，handler 会走到 body 解码才报错。
			request := httptest.NewRequest(http.MethodPost, testCase.path, strings.NewReader("{"))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			body := recorder.Body.String()
			if recorder.Code == http.StatusNotFound {
				t.Fatalf("route not matched: %s", testCase.path)
			}
			if strings.Contains(body, testCase.mustNotSay) {
				t.Fatalf("handler failed to extract the path parameter (response=%q); "+
					"check the `path:` struct tag against the registered route pattern", body)
			}
			if !strings.Contains(body, "invalid json body") {
				t.Fatalf("expected the request to reach body decoding, got %q", body)
			}
		})
	}
}
