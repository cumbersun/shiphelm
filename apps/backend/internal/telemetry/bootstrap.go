package telemetry

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	ztrace "github.com/zeromicro/go-zero/core/trace"
	"go.opentelemetry.io/otel"
)

// MaybeEmitBootstrapSpan 在设置环境变量 TELEMETRY_BOOTSTRAP_SPAN=1/true/yes 时发出一条短命 span，
// 用于验证 OTLP 上报链路；导出失败时仍由 go-zero 注册的 otel ErrorHandler 打印 [otel] error。
func MaybeEmitBootstrapSpan(parent context.Context, tel ztrace.Config, fallbackService string) {
	if tel.Disabled {
		return
	}
	if strings.TrimSpace(tel.Endpoint) == "" {
		return
	}
	v := strings.TrimSpace(os.Getenv("TELEMETRY_BOOTSTRAP_SPAN"))
	if v != "1" && !strings.EqualFold(v, "true") && !strings.EqualFold(v, "yes") {
		return
	}
	svc := strings.TrimSpace(tel.Name)
	if svc == "" {
		svc = strings.TrimSpace(fallbackService)
	}
	if svc == "" {
		svc = "gateai-aicp"
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()

	_, span := otel.Tracer(svc + "/telemetry").Start(ctx, "telemetry.bootstrap")
	span.End()
	logx.Infof("[telemetry] emitted bootstrap span (TELEMETRY_BOOTSTRAP_SPAN=%s) for OTLP verification; export errors log as [otel]", v)
}
