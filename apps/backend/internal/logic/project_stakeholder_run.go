package logic

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/mongox"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	projectStakeholderRunRetention      = time.Hour
	projectStakeholderRunTimeout        = 3 * time.Minute
	projectStakeholderRunWriteTimeout   = 5 * time.Second
	projectStakeholderRunExpiredMessage = "项目相关方分析超时，请重试。"
)

var (
	ErrProjectStakeholderRunUnavailable = errors.New("项目相关方分析暂不可用，请稍后重试。")
	ErrProjectStakeholderRunNotFound    = errors.New("分析结果已失效，请重新发起分析。")
)

type ProjectStakeholderRun struct {
	RunID   string                      `json:"runId" bson:"runId"`
	Status  string                      `json:"status" bson:"status"`
	Result  *ProjectStakeholderAnalysis `json:"result,omitempty" bson:"result,omitempty"`
	Message string                      `json:"message,omitempty" bson:"message,omitempty"`
}

func (l *LifecycleAPILogic) StartProjectStakeholderAnalysis(projectID, sessionToken string) (*ProjectStakeholderRun, error) {
	if err := l.checkProjectStakeholderAccess(projectID); err != nil {
		return nil, err
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.MongoDB == nil {
		return nil, ErrProjectStakeholderRunUnavailable
	}
	runs := l.svcCtx.MongoDB.Collection(mongox.ProjectStakeholderRunsCollection)
	return startProjectStakeholderRun(l.ctx, runs, projectID, actor, func(ctx context.Context) (*ProjectStakeholderAnalysis, error) {
		return NewLifecycleAPILogic(ctx, l.svcCtx).AnalyzeProjectStakeholders(projectID, sessionToken)
	})
}

func startProjectStakeholderRun(ctx context.Context, runs *mongo.Collection, projectID, actor string, analyze func(context.Context) (*ProjectStakeholderAnalysis, error)) (*ProjectStakeholderRun, error) {
	now := time.Now().UTC()
	runID := uuid.NewString()
	expiresAt := now.Add(projectStakeholderRunTimeout + projectStakeholderRunWriteTimeout)
	// One active analysis per project, including across replicas. A crashed
	// worker's slot can be reclaimed once the run deadline has passed.
	filter := bson.M{"_id": projectID, "$or": bson.A{
		bson.M{"status": bson.M{"$ne": "running"}},
		bson.M{"expiresAt": bson.M{"$lte": now}},
	}}
	_, err := runs.UpdateOne(ctx, filter, bson.M{
		"$set":   bson.M{"runId": runID, "actorId": actor, "projectId": projectID, "status": "running", "expiresAt": expiresAt, "retireAt": expiresAt.Add(projectStakeholderRunRetention)},
		"$unset": bson.M{"result": "", "message": ""},
	}, options.Update().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		// Recover the ticket if the original HTTP response was interrupted.
		var running ProjectStakeholderRun
		err = runs.FindOne(ctx, bson.M{"_id": projectID, "actorId": actor, "status": "running", "expiresAt": bson.M{"$gt": now}}).Decode(&running)
		if err == nil {
			return &running, nil
		}
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrProjectStakeholderAnalysisRunning
		}
	}
	if err != nil {
		return nil, projectStakeholderRunStorageError(ctx, "start", err)
	}

	runProjectStakeholderInBackground(ctx, analyze, func(ctx context.Context, fields bson.M) {
		finishedAt := time.Now().UTC()
		fields["_id"], fields["runId"] = runID, runID
		fields["projectId"], fields["actorId"] = projectID, actor
		fields["finishedAt"], fields["retireAt"] = finishedAt, finishedAt.Add(projectStakeholderRunRetention)
		// Publish the result before releasing the project slot. A subsequent run
		// can replace the slot while the preceding result remains addressable.
		if _, err := runs.InsertOne(ctx, fields); err != nil {
			projectStakeholderRunStorageError(ctx, "publish", err)
			return
		}
		if _, err := runs.DeleteOne(ctx, bson.M{"_id": projectID, "runId": runID}); err != nil {
			projectStakeholderRunStorageError(ctx, "release", err)
		}
	})
	return &ProjectStakeholderRun{RunID: runID, Status: "running"}, nil
}

func runProjectStakeholderInBackground(ctx context.Context, analyze func(context.Context) (*ProjectStakeholderAnalysis, error), finish func(context.Context, bson.M)) {
	go func() {
		base := context.WithoutCancel(ctx)
		work, cancel := context.WithTimeout(base, projectStakeholderRunTimeout)
		defer cancel()
		result, err := analyze(work)
		fields := bson.M{"status": "succeeded", "result": result}
		if err != nil || work.Err() != nil {
			message := "项目相关方分析失败，请重试。"
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(work.Err(), context.DeadlineExceeded) {
				message = projectStakeholderRunExpiredMessage
			}
			logx.WithContext(work).Errorf("project stakeholder background analysis failed: %v", errors.Join(err, work.Err()))
			fields = bson.M{"status": "failed", "message": message}
		}
		persist, stop := context.WithTimeout(base, projectStakeholderRunWriteTimeout)
		defer stop()
		finish(persist, fields)
	}()
}

func (l *LifecycleAPILogic) ProjectStakeholderAnalysisRun(projectID, runID string) (*ProjectStakeholderRun, error) {
	if err := l.checkProjectStakeholderAccess(projectID); err != nil {
		return nil, err
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(runID); err != nil {
		return nil, ErrProjectStakeholderRunNotFound
	}
	if l.svcCtx.MongoDB == nil {
		return nil, ErrProjectStakeholderRunUnavailable
	}
	var stored struct {
		ProjectStakeholderRun `bson:",inline"`
		ExpiresAt             time.Time `bson:"expiresAt"`
	}
	err = l.svcCtx.MongoDB.Collection(mongox.ProjectStakeholderRunsCollection).FindOne(
		l.ctx, bson.M{
			"_id": bson.M{"$in": bson.A{runID, projectID}}, "runId": runID,
			"projectId": projectID, "actorId": actor, "retireAt": bson.M{"$gt": time.Now().UTC()},
		}, options.FindOne().SetSort(bson.D{{Key: "finishedAt", Value: -1}}),
	).Decode(&stored)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrProjectStakeholderRunNotFound
	}
	if err != nil {
		return nil, projectStakeholderRunStorageError(l.ctx, "read", err)
	}
	if stored.Status == "running" && !time.Now().Before(stored.ExpiresAt) {
		stored.Status, stored.Message = "failed", projectStakeholderRunExpiredMessage
	}
	return &stored.ProjectStakeholderRun, nil
}

func projectStakeholderRunStorageError(ctx context.Context, operation string, err error) error {
	logx.WithContext(ctx).Errorf("project stakeholder run storage (%s): %v", operation, err)
	return ErrProjectStakeholderRunUnavailable
}
