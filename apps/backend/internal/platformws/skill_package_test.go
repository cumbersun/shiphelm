package platformws

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"strings"
	"testing"
)

func TestSkillPackageDownloadBoundToRunAndGateway(t *testing.T) {
	for _, allowed := range []int{0, 1} {
		b, mock := newPlatformBackendMock(t)
		calls := 0
		b.SetSkillPackageResolver(func(_ context.Context, r protocol.SkillResolvePayload) (string, error) {
			calls++
			if r.PackageObjectID != "object-1" {
				t.Fatal("unpinned object")
			}
			return "https://storage/package", nil
		})
		ref := protocol.SkillRef{SkillID: "skill", Version: "7", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object-1"}
		raw, _ := json.Marshal([]protocol.SkillRef{ref})
		mock.ExpectQuery(`SELECT count\(\*\) FROM local_conversation_runs`).WithArgs("run", "gateway", string(raw)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(allowed))
		result, err := b.ResolveSkill(context.Background(), "gateway", "run", protocol.SkillResolvePayload{SkillID: ref.SkillID, Version: ref.Version, Digest: ref.Digest, PackageObjectID: ref.PackageObjectID})
		if allowed == 0 && (err == nil || calls != 0) {
			t.Fatal("unreferenced package downloaded")
		}
		if allowed == 1 && (err != nil || calls != 1 || result.DownloadURL != "https://storage/package" || result.PackageObjectID != "object-1") {
			t.Fatalf("resolution failed: %+v %v", result, err)
		}
	}
}
