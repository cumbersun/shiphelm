// External research material validation tests.
// @owner Codrive
package workflowexecution

import (
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestResearchMaterialMatchesGatewayDownloadLimit(t *testing.T) {
	m := ResearchMaterial{OutputID: "report", SourceMaterialID: "report", Title: "报告", Mime: "text/html", Size: 100 * 1024 * 1024, SHA256: strings.Repeat("a", 64), GatewayID: uuid.NewString(), WorkspaceRef: "wsref_" + uuid.NewString(), RelativePath: "reports/report.html"}
	if err := validateResearchMaterial(m); err != nil {
		t.Fatal(err)
	}
	m.Size++
	if err := validateResearchMaterial(m); err == nil {
		t.Fatal("accepted a report larger than Gateway can read")
	}
}

func TestResearchMaterialRequiresCurrentExecutionGateway(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, _ := db.DB()
	defer connection.Close()
	connection.SetMaxOpenConns(1)
	db.Exec("CREATE TABLE local_conversations(workflow_step_id text,user_id text,gateway_id text)")
	db.Exec("CREATE TABLE local_gateway_devices(id text,user_id text,revoked_at datetime,bound_at datetime)")
	db.Exec("INSERT INTO local_conversations VALUES ('downstream','alice','current-device')")
	rt := Runtime{DB: db, ActorID: "alice"}
	material := DocumentMaterial{SourceType: "EXTERNAL_RESEARCH", GatewayID: "original-device"}
	if err := rt.CheckDocumentGateway("downstream", material); err == nil {
		t.Fatal("wrong Gateway accepted for external research")
	}
	material.GatewayID = "current-device"
	if err := rt.CheckDocumentGateway("downstream", material); err != nil {
		t.Fatal(err)
	}
}

func TestResearchZIPFormat(t *testing.T) {
	m := ResearchMaterial{OutputID: "report", SourceMaterialID: "zip", Title: "报告 ZIP", Mime: "application/zip", Size: 10, SHA256: strings.Repeat("a", 64), GatewayID: uuid.NewString(), WorkspaceRef: "wsref_" + uuid.NewString(), RelativePath: "reports/report.zip"}
	if err := validateResearchMaterial(m); err != nil {
		t.Fatal(err)
	}
}

func TestResearchLarkLinkValidation(t *testing.T) {
	m := ResearchMaterial{OutputID: "report", SourceMaterialID: "lark", Title: "Lark", URL: "https://example.larksuite.com/docx/one"}
	if err := validateResearchMaterial(m); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"http://example.larksuite.com/docx/one", "https://evil.com/docx/one", "https://larksuite.com.evil.com/docx/one", "javascript:alert(1)"} {
		m.URL = u
		if validateResearchMaterial(m) == nil {
			t.Fatal("invalid link accepted", u)
		}
	}
}
