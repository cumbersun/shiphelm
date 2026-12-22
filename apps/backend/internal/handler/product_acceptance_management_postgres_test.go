package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type managementHTTPOutbox struct{ repo.ActivityOutboxRepository }

func (managementHTTPOutbox) CreateInTx(ctx context.Context, tx *gorm.DB, in repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	return repo.ActivityOutboxRecord{}, tx.WithContext(ctx).Exec(`INSERT INTO acceptance_http_outbox(payload) VALUES (?::jsonb)`, string(in.EventPayload)).Error
}
func TestAcceptanceManagementHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture marker missing")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS username text;ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url text;ALTER TABLE users ADD COLUMN IF NOT EXISTS department text;CREATE TABLE acceptance_http_outbox(payload jsonb)`).Error; err != nil {
		t.Fatal(err)
	}
	pmo, reviewer, pd := uuid.NewString(), uuid.NewString(), uuid.NewString()
	req, task, project, business, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	var role string
	if err := tx.Raw(`SELECT id FROM roles WHERE role_key='PD' LIMIT 1`).Scan(&role).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	submitted := at.Add(-time.Minute)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,status,username) VALUES (?,'ACTIVE','pmo'),(?,'ACTIVE','reviewer'),(?,'ACTIVE','execution PD')`, []any{pmo, reviewer, pd}},
		{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
		{`INSERT INTO business(id) VALUES (?)`, []any{business}},
		{`INSERT INTO projects(id,space_id) VALUES (?,?)`, []any{project, space}},
		{`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, []any{space}},
		{`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, []any{space, business}},
		{`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-HTTP-MANUAL','management HTTP source',?,?,'L3')`, []any{req, project, business}},
		{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, []any{uuid.NewString(), req, pd, role}},
		{`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, []any{task, req, pd, at}},
		{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"resultHtml":"<p>ok</p>"}',1,1,?,'{"resultHtml":"<p>ok</p>"}',?,?)`, []any{uuid.NewString(), task, req, submitted, pd, submitted}},
	} {
		if err := tx.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	conf := config.Config{ProductAcceptanceReview: config.ProductAcceptanceReviewConf{PMOUserID: pmo}, LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://codrive.test"}}
	service := &svc.ServiceContext{Config: conf, DefaultDB: tx, ActivityOutboxRepo: managementHTTPOutbox{}}
	service.MissionsModel = model.NewMissionModel(tx)
	request := func(handler http.HandlerFunc, method, url, body, user string, admin bool, selection string) *httptest.ResponseRecorder {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
		permissions := map[string]interface{}{"is_system_admin": admin, "authorized_space_ids": []string{}}
		if user == pd && !admin {
			permissions["authorized_business_ids"] = []string{business}
		}
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissions)
		r := httptest.NewRequest(method, url, strings.NewReader(body)).WithContext(ctx)
		if selection != "" {
			r = pathvar.WithVars(r, map[string]string{"selectionId": selection, "id": selection})
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	secondReviewer, deletedReviewer := uuid.NewString(), uuid.NewString()
	if err := tx.Exec(`INSERT INTO users(id,status,username,deleted_at) VALUES (?,'ACTIVE','reviewer second',NULL),(?,'ACTIVE','reviewer deleted',now())`, secondReviewer, deletedReviewer).Error; err != nil {
		t.Fatal(err)
	}
	inactiveReviewer := uuid.NewString()
	if err := tx.Exec(`INSERT INTO users(id,status,username) VALUES (?,'INACTIVE','reviewer inactive')`, inactiveReviewer).Error; err != nil {
		t.Fatal(err)
	}
	peoplePage := request(ListAcceptanceReviewersHandler(service), "GET", "/api/product-acceptance-review/reviewers?keyword=reviewer", "", pmo, false, "")
	if peoplePage.Code != 200 || !strings.Contains(peoplePage.Body.String(), reviewer) || strings.Contains(peoplePage.Body.String(), inactiveReviewer) || strings.Contains(peoplePage.Body.String(), deletedReviewer) || strings.Contains(peoplePage.Body.String(), "openId") {
		t.Fatalf("manager reviewer directory %d %s", peoplePage.Code, peoplePage.Body.String())
	}
	firstPeople := request(ListAcceptanceReviewersHandler(service), "GET", "/api/product-acceptance-review/reviewers?keyword=reviewer&pageSize=1", "", pmo, false, "")
	var firstPeopleData struct {
		Data productacceptance.ReviewerPage `json:"data"`
	}
	if err := json.Unmarshal(firstPeople.Body.Bytes(), &firstPeopleData); err != nil || firstPeople.Code != 200 || len(firstPeopleData.Data.Items) != 1 || !firstPeopleData.Data.HasMore {
		t.Fatalf("reviewer first page %d %s", firstPeople.Code, firstPeople.Body.String())
	}
	secondPeople := request(ListAcceptanceReviewersHandler(service), "GET", "/api/product-acceptance-review/reviewers?keyword=reviewer&pageSize=1&cursor="+firstPeopleData.Data.NextCursor, "", pmo, false, "")
	var secondPeopleData struct {
		Data productacceptance.ReviewerPage `json:"data"`
	}
	if err := json.Unmarshal(secondPeople.Body.Bytes(), &secondPeopleData); err != nil || secondPeople.Code != 200 || len(secondPeopleData.Data.Items) != 1 || secondPeopleData.Data.HasMore || secondPeopleData.Data.Items[0].Value == firstPeopleData.Data.Items[0].Value {
		t.Fatalf("reviewer second page %d %s", secondPeople.Code, secondPeople.Body.String())
	}
	invalidPeople := request(ListAcceptanceReviewersHandler(service), "GET", "/api/product-acceptance-review/reviewers?cursor=not-a-uuid", "", pmo, false, "")
	if invalidPeople.Code != 400 {
		t.Fatalf("invalid reviewer cursor %d", invalidPeople.Code)
	}
	// Retained legacy errors must no longer appear in active HTTP diagnostics.
	privateFailure := "raw queue error " + uuid.NewString()
	if err := tx.Exec(`UPDATE product_acceptance_source_changes SET attempts=1,last_error=? WHERE requirement_id=?`, privateFailure, req).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`UPDATE product_acceptance_identity_changes SET attempts=1,last_error=? WHERE user_id=?`, privateFailure, pd).Error; err != nil {
		t.Fatal(err)
	}
	queueURL := "/api/product-acceptance-review/diagnostics?requirementId=" + req
	queued := request(ListAcceptanceDiagnosticsHandler(service), "GET", queueURL, "", pmo, false, "")
	if queued.Code != 200 || !strings.Contains(queued.Body.String(), `"entries":[]`) || strings.Contains(queued.Body.String(), privateFailure) || queued.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("retired queue exposed in active diagnostics %d %s", queued.Code, queued.Body.String())
	}
	ownQueue := request(ListAcceptanceDiagnosticsHandler(service), "GET", queueURL, "", pd, true, "")
	if ownQueue.Code != 200 || !strings.Contains(ownQueue.Body.String(), `"entries":[]`) {
		t.Fatalf("execution admin queue exposure %d %s", ownQueue.Code, ownQueue.Body.String())
	}
	// A first collection failure may have no candidate history. A soft-deleted
	// primary PD relation must still protect that executor's unpublished queue.
	if err := tx.Exec(`UPDATE requirement_participants SET deleted_at=clock_timestamp() WHERE requirement_id=? AND user_id=?`, req, pd).Error; err != nil {
		t.Fatal(err)
	}
	removedQueue := request(ListAcceptanceDiagnosticsHandler(service), "GET", queueURL, "", pd, true, "")
	if removedQueue.Code != 200 || !strings.Contains(removedQueue.Body.String(), `"entries":[]`) {
		t.Fatalf("removed executor without history saw private queue %d %s", removedQueue.Code, removedQueue.Body.String())
	}
	if err := tx.Exec(`UPDATE requirement_participants SET deleted_at=NULL WHERE requirement_id=? AND user_id=?`, req, pd).Error; err != nil {
		t.Fatal(err)
	}
	if ordinary := request(ListAcceptanceDiagnosticsHandler(service), "GET", queueURL, "", reviewer, false, ""); ordinary.Code != 403 {
		t.Fatalf("ordinary queue permission %d", ordinary.Code)
	}
	// A display label never grants PMO identity; a real business-line read
	// scope likewise must not grant management diagnostics.
	if err := tx.Exec(`UPDATE users SET username='PMO' WHERE id=?`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []string{reviewer, pd} {
		if denied := request(ListAcceptanceDiagnosticsHandler(service), "GET", queueURL, "", viewer, false, ""); denied.Code != http.StatusForbidden {
			t.Fatal("PMO display name or business read scope granted diagnostics", denied.Code, denied.Body.String())
		}
		if capability := request(GetAcceptanceCapabilitiesHandler(service), "GET", "/api/product-acceptance-review/capabilities", "", viewer, false, ""); capability.Code != http.StatusOK || !strings.Contains(capability.Body.String(), `"canManage":false`) {
			t.Fatal("untrusted management capability", capability.Code, capability.Body.String())
		}
	}
	if err := tx.Exec(`UPDATE users SET username='reviewer' WHERE id=?`, reviewer).Error; err != nil {
		t.Fatal(err)
	}

	if err := tx.Exec(`UPDATE product_acceptance_source_changes SET completed_revision=revision,attempts=0,last_error=NULL WHERE requirement_id=?`, req).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`UPDATE product_acceptance_identity_changes SET completed_revision=revision,attempts=0,last_error=NULL WHERE user_id=?`, pd).Error; err != nil {
		t.Fatal(err)
	}

	createBody := fmt.Sprintf(`{"requirementId":%q,"role":"owner","reviewerId":%q,"reason":"manual HTTP check","idempotencyKey":"http-manual"}`, req, reviewer)
	created := request(CreateManualAcceptanceReviewHandler(service), "POST", "/api/product-acceptance-review/manual", createBody, pmo, false, "")
	if created.Code != 200 {
		t.Fatalf("manual HTTP %d %s", created.Code, created.Body.String())
	}
	var response struct {
		Data productacceptance.ManagementOutcome `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil || response.Data.MissionID == "" {
		t.Fatalf("manual response %s %v", created.Body.String(), err)
	}

	// Published notification failures expose only the current task's retry
	// progress. Old recipients and ended tasks are not actionable exceptions.
	activeDelivery, oldDelivery := uuid.NewString(), uuid.NewString()
	for _, entry := range []struct{ id, recipient string }{{activeDelivery, reviewer}, {oldDelivery, pmo}} {
		if err := tx.Exec(`INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,state,attempt_count,last_error,next_attempt_at) VALUES (?,?,?,?,'{}','error',2,'private notification provider fault',clock_timestamp())`, entry.id, response.Data.MissionID, entry.recipient, uuid.NewString()).Error; err != nil {
			t.Fatal(err)
		}
	}
	noticesURL := "/api/product-acceptance-review/diagnostics?requirementId=" + req
	notices := request(ListAcceptanceDiagnosticsHandler(service), "GET", noticesURL, "", pmo, false, "")
	if notices.Code != 200 || !strings.Contains(notices.Body.String(), activeDelivery) || strings.Contains(notices.Body.String(), oldDelivery) || !strings.Contains(notices.Body.String(), `"message":"notification_failed"`) || !strings.Contains(notices.Body.String(), `"attempts":2`) || !strings.Contains(notices.Body.String(), `"nextAttemptAt":`) || strings.Contains(notices.Body.String(), "private notification provider fault") {
		t.Fatalf("notification diagnostics %d %s", notices.Code, notices.Body.String())
	}
	if err := tx.Exec(`UPDATE missions SET status='completed' WHERE id=?`, response.Data.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	endedNotices := request(ListAcceptanceDiagnosticsHandler(service), "GET", noticesURL, "", pmo, false, "")
	if endedNotices.Code != 200 || strings.Contains(endedNotices.Body.String(), activeDelivery) || strings.Contains(endedNotices.Body.String(), oldDelivery) {
		t.Fatalf("ended notification diagnostics %d %s", endedNotices.Code, endedNotices.Body.String())
	}
	if err := tx.Exec(`UPDATE missions SET status='pending' WHERE id=?`, response.Data.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`UPDATE product_acceptance_deliveries SET state='skipped' WHERE id IN ?`, []string{activeDelivery, oldDelivery}).Error; err != nil {
		t.Fatal(err)
	}

	observer := request(GetMissionAcceptanceHandler(service), "GET", "/api/missions/m/acceptance", "", pd, false, response.Data.MissionID)
	if observer.Code != 200 || !strings.Contains(observer.Body.String(), `"canEditMetadata":false`) {
		t.Fatalf("read-only business scope metadata privilege %d %s", observer.Code, observer.Body.String())
	}
	forbiddenMetadata := request(PatchMissionHandler(service), "PATCH", "/api/missions/m", `{"priority":"P1","idempotencyKey":"observer-edit","expectedMissionVersion":1,"expectedResultVersion":0}`, pd, false, response.Data.MissionID)
	if forbiddenMetadata.Code != 403 {
		t.Fatalf("ordinary read scope edited metadata %d %s", forbiddenMetadata.Code, forbiddenMetadata.Body.String())
	}
	var publishedSpace string
	if err := tx.Table("missions").Select("space_id").Where("id=?", response.Data.MissionID).Scan(&publishedSpace).Error; err != nil {
		t.Fatal(err)
	}
	assignedPage := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&taskType=acceptance", "", reviewer, false, "")
	if assignedPage.Code != 200 || !strings.Contains(assignedPage.Body.String(), response.Data.MissionID) || !strings.Contains(assignedPage.Body.String(), `"total":1`) {
		t.Fatalf("assigned reviewer without business scope cannot find own acceptance task %d %s", assignedPage.Code, assignedPage.Body.String())
	}
	foreignTask, foreignRequirement, foreignSelection, orphanTask, normalTask := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, fixture := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, []any{foreignRequirement}},
		{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual','{}','{}')`, []any{foreignSelection, foreignRequirement}},
		{`INSERT INTO missions(id,space_id,title,task_type,status) VALUES (?,?,'foreign published review','acceptance','pending'),(?,?,'orphan acceptance','acceptance','pending'),(?,?,'normal owned task','normal','pending')`, []any{foreignTask, publishedSpace, orphanTask, publishedSpace, normalTask, publishedSpace}},
		{`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, []any{foreignTask, foreignSelection, foreignRequirement, secondReviewer, pd}},
		{`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER'),(?,?,?,'WATCHER'),(?,?,?,'OWNER'),(?,?,?,'OWNER')`, []any{uuid.NewString(), foreignTask, secondReviewer, uuid.NewString(), foreignTask, reviewer, uuid.NewString(), orphanTask, reviewer, uuid.NewString(), normalTask, reviewer}},
		{`INSERT INTO mission_business(mission_id,business_id,business_type) VALUES (?,?,'LEAD'),(?,?,'LEAD'),(?,?,'LEAD')`, []any{foreignTask, business, orphanTask, business, normalTask, business}},
	} {
		if err := tx.Exec(fixture.sql, fixture.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, suffix := range []string{"", "&businessId=" + business, "&assigneeUserId=" + reviewer, "&pageSize=1&page=1", "&taskType=acceptance&acceptanceResult=unselected", "&acceptanceReviewerId=" + secondReviewer + "&scopeBusinessIds=" + business + "&restrictVisibility=false"} {
		page := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+suffix, "", reviewer, false, "")
		if page.Code != 200 || !strings.Contains(page.Body.String(), response.Data.MissionID) || !strings.Contains(page.Body.String(), `"total":1`) || strings.Contains(page.Body.String(), foreignTask) || strings.Contains(page.Body.String(), orphanTask) || strings.Contains(page.Body.String(), normalTask) {
			t.Fatalf("assigned visibility or pagination leaked other tasks (%s): %d %s", suffix, page.Code, page.Body.String())
		}
	}
	for _, suffix := range []string{"&businessId=" + uuid.NewString(), "&assigneeUserId=" + secondReviewer, "&taskType=normal", "&keyword=never-matches", "&pageSize=1&page=2"} {
		page := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+suffix, "", reviewer, false, "")
		if page.Code != 200 || strings.Contains(page.Body.String(), response.Data.MissionID) || strings.Contains(page.Body.String(), foreignTask) {
			t.Fatalf("explicit filter bypassed by assigned visibility (%s): %d %s", suffix, page.Code, page.Body.String())
		}
	}
	wrongSpace := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+uuid.NewString(), "", reviewer, false, "")
	if wrongSpace.Code != 200 || !strings.Contains(wrongSpace.Body.String(), `"total":0`) {
		t.Fatalf("assigned task escaped explicit space: %d %s", wrongSpace.Code, wrongSpace.Body.String())
	}
	observerPage := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace, "", pd, false, "")
	if observerPage.Code != 200 || !strings.Contains(observerPage.Body.String(), foreignTask) || !strings.Contains(observerPage.Body.String(), normalTask) {
		t.Fatalf("existing business visibility lost: %d %s", observerPage.Code, observerPage.Body.String())
	}
	for _, scope := range []struct {
		businessID string
		total      int
	}{{uuid.NewString(), 1}, {business, 4}} {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, reviewer)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{scope.businessID}, "authorized_space_ids": []string{}})
		w := httptest.NewRecorder()
		ListMissionsHandler(service)(w, httptest.NewRequest("GET", "/api/missions?spaceId="+publishedSpace, nil).WithContext(ctx))
		var page struct {
			Data struct {
				Total int `json:"total"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != 200 || page.Data.Total != scope.total || !strings.Contains(w.Body.String(), response.Data.MissionID) {
			t.Fatalf("business and assigned scopes not unioned without duplication: %d %s error=%v", w.Code, w.Body.String(), err)
		}
	}
	for _, filter := range []string{"businessId=invalid", "assigneeUserId=invalid", "iterationId=invalid"} {
		page := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&"+filter, "", reviewer, false, "")
		if page.Code != 400 {
			t.Fatalf("invalid list identity (%s): %d %s", filter, page.Code, page.Body.String())
		}
	}
	for _, filter := range []string{"taskType=acceptance", "acceptanceResult=unselected"} {
		page := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&"+filter, "", pmo, true, "")
		if page.Code != 200 || !strings.Contains(page.Body.String(), `"taskType":"acceptance"`) || !strings.Contains(page.Body.String(), `"acceptanceResult":null`) {
			t.Fatalf("published acceptance list %d %s", page.Code, page.Body.String())
		}
	}
	none := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&acceptanceResult=passed", "", pmo, true, "")
	if none.Code != 200 || strings.Contains(none.Body.String(), response.Data.MissionID) {
		t.Fatalf("result filter leaked other tasks %d %s", none.Code, none.Body.String())
	}
	canceledPage := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&status=canceled", "", pmo, true, "")
	if canceledPage.Code != 200 || strings.Contains(canceledPage.Body.String(), response.Data.MissionID) {
		t.Fatalf("canceled filter %d %s", canceledPage.Code, canceledPage.Body.String())
	}
	invalidFilter := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&taskType=secret", "", pmo, true, "")
	if invalidFilter.Code != 400 {
		t.Fatalf("invalid task type %d", invalidFilter.Code)
	}
	for _, person := range []string{reviewer, pmo} {
		capability := request(GetMissionAcceptanceHandler(service), "GET", "/api/missions/m/acceptance", "", person, false, response.Data.MissionID)
		if capability.Code != 200 || !strings.Contains(capability.Body.String(), `"canEditMetadata":true`) {
			t.Fatalf("metadata capability %d %s", capability.Code, capability.Body.String())
		}
	}
	again := request(CreateManualAcceptanceReviewHandler(service), "POST", "/api/product-acceptance-review/manual", createBody, pmo, false, "")
	if again.Code != 200 || again.Body.String() != created.Body.String() {
		t.Fatalf("manual replay %d %s", again.Code, again.Body.String())
	}
	var count int64
	if err := tx.Table("acceptance_http_outbox").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("source/task events %d %v", count, err)
	}
	// A published task must use the normal task transfer API, even for managers.
	published := request(OverrideAcceptanceAssigneeHandler(service), "PUT", "/api/product-acceptance-review/selections/s/assignee", fmt.Sprintf(`{"reviewerId":%q,"reason":"wrong entry","idempotencyKey":"published","expectedVersion":0}`, pmo), pmo, false, response.Data.SelectionID)
	if published.Code != 422 {
		t.Fatalf("published override %d %s", published.Code, published.Body.String())
	}
	publicListURL := "/api/missions?spaceId=" + publishedSpace
	publicBefore := request(ListMissionsHandler(service), "GET", publicListURL, "", pd, false, "")
	capabilityBefore := request(GetMissionAcceptanceHandler(service), "GET", "/api/missions/m/acceptance", "", pd, false, response.Data.MissionID)
	if publicBefore.Code != http.StatusOK || !strings.Contains(publicBefore.Body.String(), response.Data.MissionID) || capabilityBefore.Code != http.StatusOK {
		t.Fatal("ordinary reader cannot inspect already published task", publicBefore.Code, publicBefore.Body.String(), capabilityBefore.Code)
	}
	var requirementBefore string
	if err := tx.Raw(`SELECT to_jsonb(r)::text FROM requirements r WHERE id=?`, req).Row().Scan(&requirementBefore); err != nil {
		t.Fatal(err)
	}
	// Build an unpublished second-role arrangement with immutable source facts.
	var selected productacceptance.SelectionRecord
	if err := tx.Where("id=?", response.Data.SelectionID).Take(&selected).Error; err != nil {
		t.Fatal(err)
	}
	second := uuid.NewString()
	if err := tx.Exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,diagnostic) VALUES (?,?,1,'leader','manual',?::jsonb,'{}','{"message":"repair needed"}')`, second, req, string(selected.FrozenFacts)).Error; err != nil {
		t.Fatal(err)
	}
	publicAfter := request(ListMissionsHandler(service), "GET", publicListURL, "", pd, false, "")
	capabilityAfter := request(GetMissionAcceptanceHandler(service), "GET", "/api/missions/m/acceptance", "", pd, false, response.Data.MissionID)
	var requirementAfter string
	if err := tx.Raw(`SELECT to_jsonb(r)::text FROM requirements r WHERE id=?`, req).Row().Scan(&requirementAfter); err != nil {
		t.Fatal(err)
	}
	if publicAfter.Code != http.StatusOK || publicAfter.Body.String() != publicBefore.Body.String() || capabilityAfter.Code != http.StatusOK || capabilityAfter.Body.String() != capabilityBefore.Body.String() || requirementAfter != requirementBefore {
		t.Fatal("unpublished role altered public list/count/capability or source properties", publicAfter.Code, publicAfter.Body.String(), capabilityAfter.Code, capabilityAfter.Body.String())
	}
	url := "/api/product-acceptance-review/diagnostics?requirementId=" + req + "&pageSize=1"
	page := request(ListAcceptanceDiagnosticsHandler(service), "GET", url, "", pmo, false, "")
	if page.Code != 200 || !strings.Contains(page.Body.String(), `"spaceId":"`+publishedSpace+`"`) || !strings.Contains(page.Body.String(), second) || strings.Contains(page.Body.String(), "total") {
		t.Fatalf("diagnostics %d %s", page.Code, page.Body.String())
	}
	hidden := request(ListAcceptanceDiagnosticsHandler(service), "GET", url, "", pd, true, "")
	if hidden.Code != 200 || strings.Contains(hidden.Body.String(), second) || !strings.Contains(hidden.Body.String(), `"entries":[]`) || !strings.Contains(hidden.Body.String(), `"hasMore":false`) || strings.Contains(hidden.Body.String(), "total") || strings.Contains(hidden.Body.String(), "nextCursor") {
		t.Fatalf("admin executor saw uncreated second role %d %s", hidden.Code, hidden.Body.String())
	}
	// The same administrator must remain able to inspect another executor's
	// candidate. This is a private projection fixture, not source qualification.
	otherRequirement, otherPD := uuid.NewString(), uuid.NewString()
	otherFacts, _ := json.Marshal(productacceptance.CandidateFacts{FrozenFacts: productacceptance.FrozenFacts{RequirementID: otherRequirement, RequirementNo: "REQ-OTHER-PRIVATE", Title: "other executor diagnostic", SpaceID: space, ExecutionPDID: otherPD}, State: "quarantined", Reason: "business_missing", Revision: 1})
	if err := tx.Exec(`INSERT INTO product_acceptance_candidate_revisions(requirement_id,revision,facts,valid_from) VALUES (?,1,?::jsonb,clock_timestamp())`, otherRequirement, string(otherFacts)).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`INSERT INTO product_acceptance_candidates(requirement_id,revision,state,execution_pd_id,isolation_reason) VALUES (?,1,'quarantined',?,'business_missing')`, otherRequirement, otherPD).Error; err != nil {
		t.Fatal(err)
	}
	otherPage := request(ListAcceptanceDiagnosticsHandler(service), "GET", "/api/product-acceptance-review/diagnostics?requirementId="+otherRequirement+"&pageSize=1", "", pd, true, "")
	if otherPage.Code != http.StatusOK || !strings.Contains(otherPage.Body.String(), otherRequirement) || !strings.Contains(otherPage.Body.String(), "REQ-OTHER-PRIVATE") || !strings.Contains(otherPage.Body.String(), `"hasMore":false`) || strings.Contains(otherPage.Body.String(), "total") || strings.Contains(otherPage.Body.String(), second) {
		t.Fatal("administrator visibility incorrectly global or exposed own hidden count", otherPage.Code, otherPage.Body.String())
	}
	overrideBody := fmt.Sprintf(`{"reviewerId":%q,"reason":"explicit repair","idempotencyKey":"http-override","expectedVersion":0}`, reviewer)
	denied := request(OverrideAcceptanceAssigneeHandler(service), "PUT", "/api/product-acceptance-review/selections/s/assignee", overrideBody, pd, true, second)
	if denied.Code != 403 {
		t.Fatalf("own unpublished override %d %s", denied.Code, denied.Body.String())
	}
	override := request(OverrideAcceptanceAssigneeHandler(service), "PUT", "/api/product-acceptance-review/selections/s/assignee", overrideBody, pmo, false, second)
	if override.Code != 200 || !strings.Contains(override.Body.String(), `"assignmentVersion":1`) {
		t.Fatalf("override %d %s", override.Code, override.Body.String())
	}
	stale := request(OverrideAcceptanceAssigneeHandler(service), "PUT", "/api/product-acceptance-review/selections/s/assignee", strings.Replace(overrideBody, "http-override", "stale", 1), pmo, false, second)
	if stale.Code != 409 {
		t.Fatalf("stale override %d %s", stale.Code, stale.Body.String())
	}
	missingVersion := request(OverrideAcceptanceAssigneeHandler(service), "PUT", "/api/product-acceptance-review/selections/s/assignee", fmt.Sprintf(`{"reviewerId":%q,"reason":"missing","idempotencyKey":"missing"}`, reviewer), pmo, false, second)
	if missingVersion.Code != 400 {
		t.Fatalf("missing version %d", missingVersion.Code)
	}
	for _, suffix := range []string{"&pageSize=bad", "&pageSize=0", "&pageSize=101", "&cursor=invalid"} {
		if w := request(ListAcceptanceDiagnosticsHandler(service), "GET", strings.Replace(url, "&pageSize=1", "", 1)+suffix, "", pmo, false, ""); w.Code != 400 {
			t.Fatalf("invalid pagination %s %d", suffix, w.Code)
		}
	}
	// Actual reviewer transfer accepts an active platform account even when
	// that Leader/explicit reviewer has no resource-pool PD profile.
	patchBody := fmt.Sprintf(`{"acceptanceAction":"assign_reviewer","newReviewerId":%q,"actionReason":"explicit actual reviewer","idempotencyKey":"http-task-transfer","expectedMissionVersion":1,"expectedResultVersion":0}`, pmo)
	transferred := request(PatchMissionHandler(service), "PATCH", "/api/missions/"+response.Data.MissionID, patchBody, pmo, false, response.Data.MissionID)
	if transferred.Code != 200 || !strings.Contains(transferred.Body.String(), `"reviewerId":"`+pmo+`"`) {
		t.Fatalf("active platform transfer %d %s", transferred.Code, transferred.Body.String())
	}
	for _, person := range []string{reviewer, pmo} {
		page := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&taskType=acceptance", "", person, false, "")
		if page.Code != 200 || strings.Contains(page.Body.String(), response.Data.MissionID) != (person == pmo) {
			t.Fatalf("transfer list visibility for %s: %d %s", person, page.Code, page.Body.String())
		}
	}
	metadataBody := `{"priority":"P1","estimateDays":null,"idempotencyKey":"http-metadata","expectedMissionVersion":2,"expectedResultVersion":0}`
	edited := request(PatchMissionHandler(service), "PATCH", "/api/missions/"+response.Data.MissionID, metadataBody, pmo, false, response.Data.MissionID)
	if edited.Code != 200 || !strings.Contains(edited.Body.String(), `"estimateDays":null`) || !strings.Contains(edited.Body.String(), `"missionVersion":3`) {
		t.Fatalf("metadata HTTP %d %s", edited.Code, edited.Body.String())
	}
	sameMetadata := strings.Replace(strings.Replace(metadataBody, "http-metadata", "http-metadata-same", 1), `"expectedMissionVersion":2`, `"expectedMissionVersion":3`, 1)
	same := request(PatchMissionHandler(service), "PATCH", "/api/missions/"+response.Data.MissionID, sameMetadata, pmo, false, response.Data.MissionID)
	if same.Code != 200 || !strings.Contains(same.Body.String(), `"missionVersion":3`) {
		t.Fatalf("no-op metadata HTTP %d %s", same.Code, same.Body.String())
	}
	var sourceEvents int64
	if err := tx.Table("acceptance_http_outbox").Where("payload->>'objectType'='requirement'").Count(&sourceEvents).Error; err != nil || sourceEvents != 1 {
		t.Fatalf("metadata changed requirement dynamics %d %v", sourceEvents, err)
	}
	// PMO changes are resolved per request and revoke the former manager.
	service.Config.ProductAcceptanceReview.PMOUserID = reviewer
	if old := request(ListAcceptanceDiagnosticsHandler(service), "GET", url, "", pmo, false, ""); old.Code != 403 {
		t.Fatalf("former PMO retained authorization %d", old.Code)
	}
	if current := request(ListAcceptanceDiagnosticsHandler(service), "GET", url, "", reviewer, false, ""); current.Code != 200 {
		t.Fatalf("new PMO denied %d", current.Code)
	}
	confirmed := request(SaveMissionAcceptanceResultHandler(service), "PUT", "/api/missions/m/acceptance/result", `{"result":"conditional_passed","expectedVersion":0,"idempotencyKey":"list-result"}`, pmo, false, response.Data.MissionID)
	if confirmed.Code != 200 {
		t.Fatalf("result update for list %d %s", confirmed.Code, confirmed.Body.String())
	}
	latest := request(ListMissionsHandler(service), "GET", "/api/missions?spaceId="+publishedSpace+"&acceptanceResult=conditional_passed", "", pmo, true, "")
	if latest.Code != 200 || !strings.Contains(latest.Body.String(), `"acceptanceResult":"conditional_passed"`) {
		t.Fatalf("latest public result projection %d %s", latest.Code, latest.Body.String())
	}

}
