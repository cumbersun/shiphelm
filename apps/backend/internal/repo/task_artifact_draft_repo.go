package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/google/uuid"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

// ErrArtifactDraftObjectNotFound 表示这条 DRAFT 存储对象已经不在可登记状态
// （被清理、被删除，或已经被别的请求登记过但没留下 Artifact）。
var ErrArtifactDraftObjectNotFound = errors.New("draft storage object is not available for registration")

// CreateArtifactFromDraftInput 的每一个业务字段都来自 prepare 阶段由 Backend 写下的绑定信息，
// 不接受调用方在 complete 时重传——这是 prepare/complete 两步之间唯一的信任边界。
type CreateArtifactFromDraftInput struct {
	StorageObjectID   string
	ActorUserID       string
	TaskID            string
	RequirementID     string
	ProjectID         string
	RequirementNodeID string
	WorkItemID        string
	ArtifactType      string
	Format            string
	MimeType          string
	FileName          string
	Title             string
	SizeBytes         int64
	ChecksumSHA256    string
}

// ArtifactDraftRegistrar 与 QualityArtifactWriteRepository 同一惯例：新增能力单开可选接口，
// 既有实现 TaskArtifactRepository 的测试替身保持源码兼容。
type ArtifactDraftRegistrar interface {
	FindByStorageObjectID(ctx context.Context, storageObjectID string) (ArtifactRecord, error)
	CreateFromDraftObject(ctx context.Context, input CreateArtifactFromDraftInput) (ArtifactRecord, bool, error)
	// DispatchArtifactFileChange 由调用方在**外层事务提交之后**触发。
	// 放在提交后是因为回滚时不该给下游发一个并不存在的 Artifact。
	DispatchArtifactFileChange(ctx context.Context, artifactID string)
}

func (r *ModelTaskArtifactRepository) FindByStorageObjectID(ctx context.Context, storageObjectID string) (ArtifactRecord, error) {
	storageObjectID = strings.TrimSpace(storageObjectID)
	if r == nil || r.conn == nil || storageObjectID == "" {
		return ArtifactRecord{}, model.ErrNotFound
	}
	return findArtifactByStorageObjectID(ctx, r.conn, storageObjectID)
}

// CreateFromDraftObject 把一条 DRAFT storage_objects 登记成正式 Artifact。
//
// 幂等与并发都靠同一把行锁：事务内先 select ... for update 锁住这条 storage_object，
// 后到的并发请求会在锁上排队，拿到锁时已经能看到前一个请求插入的 Artifact，直接返回同一条。
// 返回值第二项表示"本次是否真的新建"，false 即重放命中。
func (r *ModelTaskArtifactRepository) CreateFromDraftObject(
	ctx context.Context,
	input CreateArtifactFromDraftInput,
) (ArtifactRecord, bool, error) {
	storageObjectID := strings.TrimSpace(input.StorageObjectID)
	if r == nil || r.conn == nil || storageObjectID == "" {
		return ArtifactRecord{}, false, ErrArtifactDraftObjectNotFound
	}
	var (
		out     ArtifactRecord
		created bool
	)
	// 刻意**不**在这里开事务：本方法只在 withAgentActionTransaction 内被调用，
	// 那一层已经开了事务，并且把 svcCtx.TaskArtifactRepo 重绑到了事务连接
	// （见 logic/webhook_transaction.go 的 txSvc.TaskArtifactRepo）。
	// 再开一层会被 go-zero 以 "cannot nest transactions" 直接拒掉——
	// 2026-09-08 test 环境端到端实测踩到，单测用的 repo 替身不开事务所以测不出来。
	// 行锁因此挂在外层事务上，生命周期与审计写入一致，正是想要的语义。
	err := func(conn storex.SqlConn) error {
		var locked model.StorageObject
		// 同样是位置映射：列顺序必须与 model.StorageObject 字段声明顺序完全一致，
		// 少一列（比如 region）后面的字段就会整体错位。照抄 storage_objects_model.FindOne 的列表。
		lockQuery := `select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status,
			created_at, updated_at, created_by, updated_by, deleted_at, extra
			from "public"."storage_objects" where id = $1 and deleted_at is null for update`
		switch err := conn.QueryRowCtx(ctx, &locked, lockQuery, storageObjectID); {
		case err == nil:
		case errors.Is(err, storex.ErrNotFound):
			return ErrArtifactDraftObjectNotFound
		default:
			return err
		}

		// 拿到锁之后再查一次：并发的另一个 complete 可能已经登记完并提交。
		existing, findErr := findArtifactByStorageObjectID(ctx, conn, storageObjectID)
		if findErr == nil {
			out = existing
			created = false
			return nil
		}
		if !errors.Is(findErr, model.ErrNotFound) {
			return findErr
		}
		// 没有 Artifact 却也不是 DRAFT，说明这条对象不属于可登记的上传会话。
		if !strings.EqualFold(strings.TrimSpace(locked.Status), "DRAFT") {
			return ErrArtifactDraftObjectNotFound
		}

		storageObjects := model.NewStorageObjectsModel(conn)
		if err := storageObjects.UpdateStatus(ctx, storageObjectID, "ACTIVE"); err != nil {
			return err
		}

		actor := strings.TrimSpace(input.ActorUserID)
		artifact := &model.TaskArtifact{
			Id:                uuid.NewString(),
			TaskId:            sql.NullString{String: strings.TrimSpace(input.TaskID), Valid: strings.TrimSpace(input.TaskID) != ""},
			RequirementNodeId: strings.TrimSpace(input.RequirementNodeID),
			StorageObjectId:   storageObjectID,
			Format:            strings.TrimSpace(input.Format),
			MimeType:          strings.TrimSpace(input.MimeType),
			FileName:          sql.NullString{String: strings.TrimSpace(input.FileName), Valid: strings.TrimSpace(input.FileName) != ""},
			Title:             sql.NullString{String: strings.TrimSpace(input.Title), Valid: strings.TrimSpace(input.Title) != ""},
			SizeBytes:         sql.NullInt64{Int64: input.SizeBytes, Valid: input.SizeBytes > 0},
			ChecksumSha256:    sql.NullString{String: strings.TrimSpace(input.ChecksumSHA256), Valid: strings.TrimSpace(input.ChecksumSHA256) != ""},
			Status:            "ACTIVE",
			CreatedBy:         sql.NullString{String: actor, Valid: actor != ""},
			UpdatedBy:         sql.NullString{String: actor, Valid: actor != ""},
			Extra:             "{}",
			WorkItemId:        sql.NullString{String: strings.TrimSpace(input.WorkItemID), Valid: strings.TrimSpace(input.WorkItemID) != ""},
			ArtifactType:      firstNonEmptyArtifactType(input.ArtifactType),
			ArtifactKind:      "FILE",
		}
		if err := model.NewTaskArtifactsModel(conn).Insert(ctx, artifact); err != nil {
			return err
		}

		out = mapArtifactRow(artifact)
		out.StorageObjectID = storageObjectID
		out.ObjectKey = strings.TrimSpace(locked.ObjectKey)
		out.Bucket = strings.TrimSpace(locked.Bucket)
		now := time.Now().UTC().Unix()
		out.CreatedAt = now
		out.UpdatedAt = now
		created = true

		// Outbox 与业务写入同事务，保证"库里有 Artifact 就一定有事件"。
		return insertArtifactWebhookEvent(ctx, conn, out, ArtifactWebhookContext{
			ProjectID:         strings.TrimSpace(input.ProjectID),
			RequirementID:     strings.TrimSpace(input.RequirementID),
			TaskID:            strings.TrimSpace(input.TaskID),
			RequirementNodeID: strings.TrimSpace(input.RequirementNodeID),
			WorkItemID:        strings.TrimSpace(input.WorkItemID),
		}, "artifact.created")
	}(r.conn)
	if err != nil {
		return ArtifactRecord{}, false, err
	}
	// Context 文件变更分发不在这里做：外层事务此刻尚未提交，回滚的话就会给下游
	// 发一个并不存在的 Artifact。调用方拿 created 判断后走 afterCommitOrRun。
	return out, created, nil
}

// DispatchArtifactFileChange 供调用方在外层事务提交后触发 Context 文件变更分发。
func (r *ModelTaskArtifactRepository) DispatchArtifactFileChange(ctx context.Context, artifactID string) {
	r.dispatchFileChange(ctx, artifactID)
}

func findArtifactByStorageObjectID(ctx context.Context, conn storex.SqlConn, storageObjectID string) (ArtifactRecord, error) {
	var row model.TaskArtifact
	// 列顺序必须与 model.TaskArtifact 的字段声明顺序逐一对应：go-zero 的行扫描是按位置
	// 映射的，不看 db tag。这里照抄 defaultTaskArtifactsModel.find() 的列表，不自己另写一份。
	query := `select ta.id, coalesce(ta.task_id::text, '') as task_id, coalesce(ta.requirement_node_id::text, '') as requirement_node_id, coalesce(ta.storage_object_id::text, '') as storage_object_id, ta.format, ta.mime_type,
		ta.file_name, ta.title, ta.size_bytes, ta.checksum_sha256, ta.status, ta.created_at, ta.updated_at,
		 ta.created_by, ta.updated_by, ta.deleted_at, ta.extra, ta.work_item_id, ta.artifact_type,
		 coalesce(ta.artifact_kind, 'FILE') as artifact_kind, ta.source_url,
		 coalesce(so.object_key, '') as object_key, coalesce(so.bucket, '') as bucket
		from "public"."task_artifacts" ta
		left join "public"."storage_objects" so on so.id = ta.storage_object_id
		where ta.storage_object_id = $1 and lower(ta.status) <> 'deleted' and ta.deleted_at is null
		order by ta.created_at asc limit 1`
	switch err := conn.QueryRowCtx(ctx, &row, query, storageObjectID); {
	case err == nil:
		return mapArtifactRow(&row), nil
	case errors.Is(err, storex.ErrNotFound):
		return ArtifactRecord{}, model.ErrNotFound
	default:
		return ArtifactRecord{}, err
	}
}
