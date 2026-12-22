package larknotify

import "testing"

func TestFormatRequirementDBStatus(t *testing.T) {
	t.Parallel()
	if FormatRequirementDBStatus("ACTIVE") != "🟢 进行中" {
		t.Fatal()
	}
	if FormatRequirementDBStatus("TERMINATED") != "⛔ 已终止" {
		t.Fatal()
	}
}

func TestFormatTaskStatus(t *testing.T) {
	t.Parallel()
	if FormatTaskStatus("running") != "🔄 运行中" {
		t.Fatal()
	}
	if FormatTaskStatus("pending") != "⏳ 待执行" {
		t.Fatalf("pending: got %q", FormatTaskStatus("pending"))
	}
}
