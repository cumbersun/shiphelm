// External deliveries atomically register the report and every image without advancing the step.
// @owner Codrive
package workflowexecution

import (
	"encoding/json"
	"errors"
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

func TestResearchDeliveryIsAtomicAndIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&Instance{}, &Step{}, &Output{}, &ResearchDelivery{}, &Confirmation{}); err != nil {
		t.Fatal(err)
	}
	db.Exec("CREATE TABLE local_gateway_devices(id text,user_id text,revoked_at datetime)")
	gateway := "c6a10701-6cc1-44ee-8c50-bfd1eeac35a1"
	db.Exec("INSERT INTO local_gateway_devices(id,user_id) VALUES (?,?)", gateway, "user-1")
	db.Create(&Instance{ID: "i", WorkItemID: "task", Status: "ACTIVE"})
	db.Create(&Step{ID: "s", InstanceID: "i", NodeKey: "research", Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1}})
	graph := json.RawMessage(`{"nodes":[{"id":"research","type":"competitive-research","outputs":[{"id":"report","type":"FILE","required":true},{"id":"evidence-images","type":"FILE","required":true}]}],"edges":[]}`)
	rt := Runtime{DB: db, TaskID: "task", ActorID: "user-1", Publication: Publication{Graph: graph}, CheckWritable: func() error { return nil }}
	req := ResearchDeliveryRequest{SourceApp: "cosignal", ResearchTaskID: "research-task", ReportID: "report-one", ReportVersion: 1, ExpectedInputRevision: 1, IdempotencyKey: "delivery-1", Materials: []ResearchMaterial{{OutputID: "report", SourceMaterialID: "report-one", Title: "报告", Mime: "text/html", Size: 1024, SHA256: strings.Repeat("a", 64), GatewayID: gateway, WorkspaceRef: "wsref_603f3dc5-7f83-456f-9a2a-9b905789bbed", RelativePath: "reports/one.html"}, {OutputID: "evidence-images", SourceMaterialID: "image-one", Title: "截图", Mime: "image/png", Size: 2048, SHA256: strings.Repeat("b", 64), GatewayID: gateway, WorkspaceRef: "wsref_603f3dc5-7f83-456f-9a2a-9b905789bbed", RelativePath: "assets/one.png"}}}
	result, err := rt.RegisterResearchMaterials("i", "s", req)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := rt.RegisterResearchMaterials("i", "s", req)
	if err != nil || Hash(result) != Hash(repeated) {
		t.Fatalf("retry=%v err=%v", repeated, err)
	}
	req.ReportVersion = 2
	if _, err = rt.RegisterResearchMaterials("i", "s", req); err == nil {
		t.Fatal("same idempotency key accepted a different report version")
	}
	req.ReportVersion = 1
	var step Step
	db.First(&step, "id=?", "s")
	if step.Status != "READY" {
		t.Fatal("delivery advanced workflow")
	}
	var outputs []Output
	db.Find(&outputs, "step_id=?", "s")
	if len(outputs) != 2 {
		t.Fatalf("outputs=%d", len(outputs))
	}
	for _, o := range outputs {
		if len(o.Materials) != 1 || o.Materials[0].SourceType != "EXTERNAL_RESEARCH" {
			t.Fatalf("materials=%+v", o.Materials)
		}
		body, err := rt.DocumentContent("i", "s", o.Materials[0].MaterialRef)
		if err != nil || !strings.Contains(body, o.Materials[0].ExternalResearch.RelativePath) || !strings.Contains(body, o.Materials[0].ExternalResearch.SHA256) {
			t.Fatalf("external reference unavailable: %s, %v", body, err)
		}
	}
	versions := map[string]int64{}
	for _, o := range outputs {
		versions[o.ID] = o.MaterialVersion
		if o.OutputID == "evidence-images" {
			o.Materials = []DocumentMaterial{}
			if err := db.Save(&o).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err = rt.ConfirmDocuments("i", "s", ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInputRevision: 1, MaterialVersions: versions})
	var domainErr *Error
	if !errors.As(err, &domainErr) || domainErr.Code != "REQUIRED_DOCUMENT_MISSING" {
		t.Fatalf("missing required images must block confirmation: %v", err)
	}

	multi := req
	multi.ReportVersion = 2
	multi.IdempotencyKey = "multi"
	zip := req.Materials[0]
	zip.SourceMaterialID = "zip"
	zip.Mime = "application/zip"
	zip.RelativePath = "reports/one.zip"
	multi.Materials = append(append([]ResearchMaterial{}, req.Materials...), zip, ResearchMaterial{OutputID: "report", SourceMaterialID: "lark", Title: "在线文档", URL: "https://example.larksuite.com/docx/one"})
	first, err := rt.RegisterResearchMaterials("i", "s", multi)
	if err != nil {
		t.Fatal(err)
	}
	second, err := rt.RegisterResearchMaterials("i", "s", multi)
	if err != nil || Hash(first) != Hash(second) {
		t.Fatalf("multi retry: %v", err)
	}
	var reportOutput Output
	db.Where("step_id=? AND output_id=?", "s", "report").First(&reportOutput)
	if len(reportOutput.Materials) != 4 {
		t.Fatalf("multi materials: %+v", reportOutput.Materials)
	}
	link := reportOutput.Materials[3]
	if link.SourceType != "EXTERNAL_LINK" || link.URL != "https://example.larksuite.com/docx/one" {
		t.Fatal("Lark link lost")
	}
	if body, err := rt.DocumentContent("i", "s", link.MaterialRef); err != nil || !strings.Contains(body, link.URL) {
		t.Fatalf("Lark reference: %s %v", body, err)
	}
	formatReq := req
	formatReq.ReportVersion = 3
	formatReq.DeliveryFormat = "html"
	formatReq.IdempotencyKey = "v3-html"
	formatReq.Materials = req.Materials[:1]
	if _, err = rt.RegisterResearchMaterials("i", "s", formatReq); err != nil {
		t.Fatal(err)
	}
	formatReq.DeliveryFormat = "zip"
	formatReq.IdempotencyKey = "v3-zip"
	formatReq.Materials = []ResearchMaterial{zip}
	if _, err = rt.RegisterResearchMaterials("i", "s", formatReq); err != nil {
		t.Fatal(err)
	}
	formatReq.DeliveryFormat = "images-zip"
	formatReq.IdempotencyKey = "v3-images-zip"
	imageZip := zip
	imageZip.OutputID = "evidence-images"
	imageZip.SourceMaterialID = "screenshots-zip"
	formatReq.Materials = []ResearchMaterial{imageZip}
	if _, err = rt.RegisterResearchMaterials("i", "s", formatReq); err != nil {
		t.Fatal(err)
	}
	var before, after int64
	db.Model(&ResearchDelivery{}).Count(&before)
	if _, err = rt.RegisterResearchMaterials("i", "s", formatReq); err != nil {
		t.Fatal(err)
	}
	db.Model(&ResearchDelivery{}).Count(&after)
	if before != after {
		t.Fatal("duplicate format receipt")
	}
	formatReq.Materials[0].SHA256 = strings.Repeat("c", 64)
	if _, err = rt.RegisterResearchMaterials("i", "s", formatReq); err == nil {
		t.Fatal("format mutation accepted")
	}

	req.IdempotencyKey = "delivery-2"
	req.Materials[1].RelativePath = "../secret.png"
	if _, err = rt.RegisterResearchMaterials("i", "s", req); err == nil {
		t.Fatal("path traversal accepted")
	}
	req.Materials[1].RelativePath = "assets/one.png"
	req.Materials[1].GatewayID = "another-user-device"
	if _, err = rt.RegisterResearchMaterials("i", "s", req); err == nil {
		t.Fatal("unowned Gateway accepted")
	}
}

func TestResearchDeliveryUsesCosignalTable(t *testing.T) {
	if got := (ResearchDelivery{}).TableName(); got != "cosignal_research_deliveries" {
		t.Fatalf("table=%s", got)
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
