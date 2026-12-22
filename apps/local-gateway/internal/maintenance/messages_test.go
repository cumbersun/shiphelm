package maintenance

import (
	"bytes"
	"strings"
	"testing"
)

func TestMaintenanceLogShowsProgressAndFailure(t *testing.T) {
	var out bytes.Buffer
	job := Job{ID: "task-1", Action: "update", Status: "running", Stage: "waiting"}
	LogJob(&out, job)
	job.Status = "failed"
	job.Error = "启动失败\n原版本已恢复"
	LogJob(&out, job)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("multiline/injected log: %s", &out)
	}
	for _, want := range []string{"[INFO] [maintenance]", `task_id="task-1"`, `action="update"`, "正在等待任务完成", "[ERROR]", `启动失败\n原版本已恢复`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q: %s", want, &out)
		}
	}
	job.Status = "success"
	if JobText(job) != "已完成" || ActionText("update") != "更新服务" {
		t.Fatal("missing readable result")
	}
}
