package logic

import (
	"database/sql"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

func (l *LifecycleAPILogic) withGormWebhookTransaction(fn func(*LifecycleAPILogic) error) error {
	if l == nil || l.svcCtx == nil {
		return fn(l)
	}
	// Webhook outbox 已关闭，不再需要跨模型事务一致性。
	// GORM 事务与 sqlx 模型（如 RequirementsModel）使用不同的底层连接，
	// 强行包裹 GORM 事务会导致 sqlx 模型在独立连接上执行 UPDATE，
	// 与 GORM 事务中的写操作（如 refreshCurrentVisibleNode）竞争同一行锁。
	// 因此退化为直接调用，各模型自行管理事务。
	// Activity outbox 由调用方 enqueue* 自行写入，不走这条 GORM 包装。
	return fn(l)
}

func (l *LifecycleAPILogic) withSharedWebhookTransaction(fn func(*LifecycleAPILogic) error) (err error) {
	// Shared business mutations can update source tables, system-managed review
	// projections, and the Activity outbox. They remain atomic independently of
	// the legacy webhook switch or route migration state.
	return l.withAtomicModelTransaction(fn)
}

// withAtomicModelTransaction binds both the generated sqlx models and GORM
// repositories to one database/sql transaction. It is intentionally separate
// from the webhook feature switch: business operations that update multiple
// source tables still require atomicity when webhook publishing is disabled or
// the route has migrated away from the legacy webhook outbox.
func (l *LifecycleAPILogic) withAtomicModelTransaction(fn func(*LifecycleAPILogic) error) (err error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fn(l)
	}
	// Business mutations and their system-managed review projections must share
	// one PostgreSQL transaction even when webhook publishing is disabled. The
	// transaction-bound service below binds both GORM and sqlx models to sqlTx.
	afterCommit := make([]func(*LifecycleAPILogic), 0, 2)
	afterRollback := make([]func(*LifecycleAPILogic), 0, 1)
	sqlDB, dbErr := l.svcCtx.DefaultDB.DB()
	if dbErr != nil {
		return dbErr
	}
	sqlTx, dbErr := sqlDB.BeginTx(l.ctx, &sql.TxOptions{})
	if dbErr != nil {
		return dbErr
	}
	committed := false
	rollbackCallbacksRun := false
	runAfterRollback := func() {
		if rollbackCallbacksRun {
			return
		}
		rollbackCallbacksRun = true
		for _, run := range afterRollback {
			run(l)
		}
	}
	defer func() {
		if p := recover(); p != nil {
			_ = sqlTx.Rollback()
			runAfterRollback()
			panic(p)
		}
		if err != nil {
			_ = sqlTx.Rollback()
			runAfterRollback()
			return
		}
		if !committed {
			err = sqlTx.Commit()
			if err != nil {
				runAfterRollback()
			}
		}
	}()

	txDB := l.svcCtx.DefaultDB.Session(&gorm.Session{NewDB: true, Context: l.ctx})
	txDB.Statement.ConnPool = sqlTx
	txConn := sqladapter.ModelConnFromTransaction(sqlTx)
	txStores := svc.NewModelStores(txConn, txDB)

	txSvc := l.svcCtx.Clone()
	txSvc.DefaultDB = txDB
	txSvc.ModelStores = txStores
	txSvc.TaskArtifactRepo = repo.NewModelTaskArtifactRepository(txConn, txSvc.StorageObjectsModel, txSvc.TaskArtifactsModel)
	txSvc.ProjectRepo = repo.NewProjectRepository(txDB)
	if l.svcCtx.KnowledgeMappingRepo != nil {
		txSvc.KnowledgeMappingRepo = repo.NewKnowledgeMappingRepository(txDB)
	}
	txSvc.SpaceRepo = repo.NewSpaceRepository(txDB)
	txSvc.BusinessRepo = repo.NewBusinessRepository(txDB)
	txSvc.BusinessLinkRepo = repo.NewBusinessLinkRepository(txDB)
	if l.svcCtx.TagBusinessMappingModel != nil {
		txSvc.TagBusinessMappingModel = model.NewTagBusinessMappingModel(txConn)
	}
	if l.svcCtx.TagRepo != nil {
		txSvc.TagRepo = repo.NewTagRepository(txDB)
	}
	if l.svcCtx.RequirementTagRepo != nil {
		txSvc.RequirementTagRepo = repo.NewRequirementTagRepository(txDB)
	}
	if l.svcCtx.WebhookRepo != nil {
		txSvc.WebhookRepo = repo.NewWebhookRepository(txDB)
	}
	if l.svcCtx.TaskProgress != nil {
		txSvc.TaskProgress = l.svcCtx.TaskProgress.WithTransaction(txDB, func(run func()) {
			afterCommit = append(afterCommit, func(*LifecycleAPILogic) { run() })
		})
	}
	if l.svcCtx.ActivityOutboxRepo != nil {
		txSvc.ActivityOutboxRepo = repo.NewActivityOutboxRepository(txDB)
	}
	if l.svcCtx.FeedbackRepo != nil {
		txSvc.FeedbackRepo = repo.NewFeedbackRepository(txDB)
	}

	txLogic := *l
	txLogic.svcCtx = txSvc
	txLogic.afterCommit = &afterCommit
	txLogic.afterRollback = &afterRollback
	if err = fn(&txLogic); err != nil {
		// Any failed source-table or outbox write rolls back the whole mutation.
		return err
	}
	if err = sqlTx.Commit(); err != nil {
		return err
	}
	committed = true
	if len(afterCommit) > 0 {
		callbacks := append([]func(*LifecycleAPILogic){}, afterCommit...)
		go func() {
			for _, run := range callbacks {
				run(l)
			}
		}()
	}
	return nil
}

func withWebhookRepo(ctxSvc *svc.ServiceContext, webhookRepo repo.WebhookRepository) *svc.ServiceContext {
	if ctxSvc == nil || webhookRepo == nil {
		return ctxSvc
	}
	cloned := ctxSvc.Clone()
	cloned.WebhookRepo = webhookRepo
	return cloned
}
