package platformws

import (
	"context"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestProviderSetupRejectionRetriesOnlyCurrentUnacceptedDispatch(t *testing.T) {
	b, mock := newPlatformBackendMock(t)
	mock.ExpectExec(`UPDATE local_conversation_runs SET\s+status_reason_code=\$1,status_reason_message=\$2,\s+dispatch_retry_count=dispatch_retry_count\+1,.*WHERE id=\$5 AND gateway_id=\$6 AND status='dispatched' AND accepted_at IS NULL AND dispatch_request_id=\$7`).WithArgs("provider_setup_busy", "当前工具正在准备，等待自动重试", sqlmock.AnyArg(), sqlmock.AnyArg(), "run", "gateway", "request").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := b.Rejected(context.Background(), "gateway", "run", "request", protocol.RunRejectedPayload{Code: "provider_setup_busy", Retryable: true}); err != nil {
		t.Fatal(err)
	}
}
