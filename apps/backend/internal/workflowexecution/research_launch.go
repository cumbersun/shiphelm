// Research launch tickets refer to workflow state; they never create AI conversations.
// @owner Codrive
package workflowexecution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"github.com/google/uuid"
	"time"
)

type ResearchLaunch struct {
	ID            string     `json:"launchId" gorm:"primaryKey;size:64"`
	TicketHash    string     `json:"-" gorm:"uniqueIndex;size:64"`
	Ticket        string     `json:"-" gorm:"-"`
	UserID        string     `json:"-"`
	InstanceID    string     `json:"instanceId"`
	StepID        string     `json:"stepId"`
	WorkItemID    string     `json:"workItemId"`
	InputRevision int64      `json:"inputRevision"`
	BindingKey    string     `json:"bindingKey"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	RedeemedAt    *time.Time `json:"redeemedAt,omitempty"`
	CreatedAt     time.Time  `json:"-"`
}

func researchHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func FindResearchLaunch(ctx context.Context, store *RedisResearchLaunchStore, ticket, userID string) (ResearchLaunch, error) {
	var launch ResearchLaunch
	if len(ticket) < 32 || len(ticket) > 128 {
		return launch, fail(400, "INVALID_LAUNCH", "打开请求无效")
	}
	launch, err := store.ByTicket(ctx, researchHash(ticket))
	if err != nil {
		return launch, err
	}
	if launch.UserID != userID || !time.Now().Before(launch.ExpiresAt) {
		return launch, fail(403, "INVALID_LAUNCH", "打开请求已过期或不属于当前账号，请回原节点重试")
	}

	return launch, nil
}
func (r *Runtime) CreateResearchLaunch(instanceID, stepID string, revision int64) (ResearchLaunch, error) {
	var empty ResearchLaunch
	if r.CheckWritable == nil {
		return empty, fail(403, "FORBIDDEN", "缺少步骤写权限")
	}
	if err := r.CheckWritable(); err != nil {
		return empty, err
	}
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return empty, err
	}
	if err = writable(i, s, revision); err != nil {
		return empty, err
	}
	if n.Type != "competitive-research" {
		return empty, fail(409, "INVALID_STEP", "当前节点不是竞品调研节点")
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return empty, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(secret)
	launch := ResearchLaunch{ID: uuid.NewString(), Ticket: ticket, TicketHash: researchHash(ticket), UserID: r.ActorID, InstanceID: instanceID, StepID: stepID, WorkItemID: r.TaskID, InputRevision: revision, BindingKey: researchHash(r.ActorID + "\x00" + instanceID + "\x00" + stepID), ExpiresAt: time.Now().Add(5 * time.Minute)}
	if err = r.Launches.Create(r.DB.Statement.Context, launch); err != nil {
		return empty, err
	}
	return launch, nil
}
func (r *Runtime) RedeemResearchLaunch(ticket string) (ResearchLaunch, error) {
	launch, err := FindResearchLaunch(r.DB.Statement.Context, r.Launches, ticket, r.ActorID)
	if err != nil {
		return launch, err
	}
	if r.CheckWritable == nil {
		return launch, fail(403, "FORBIDDEN", "缺少步骤写权限")
	}
	if err = r.CheckWritable(); err != nil {
		return launch, err
	}
	i, s, n, err := r.load(launch.InstanceID, launch.StepID, true)
	if err != nil {
		return launch, err
	}
	if err = writable(i, s, launch.InputRevision); err != nil {
		return launch, err
	}
	if n.Type != "competitive-research" || launch.WorkItemID != r.TaskID {
		return launch, fail(403, "INVALID_LAUNCH", "打开目标不匹配")
	}
	return r.Launches.Redeem(r.DB.Statement.Context, launch.ID, r.ActorID, launch.TicketHash)
}

func (r *Runtime) ResearchLaunchStatus(instanceID, stepID, id string) (Values, error) {
	if _, _, _, err := r.load(instanceID, stepID, false); err != nil {
		return nil, err
	}
	launch, err := r.Launches.ByID(r.DB.Statement.Context, id)
	if err != nil {
		return nil, err
	}
	if launch.UserID != r.ActorID || launch.InstanceID != instanceID || launch.StepID != stepID {
		return nil, fail(404, "NOT_FOUND", "打开请求不存在")
	}

	status := "pending"
	if launch.RedeemedAt != nil {
		status = "redeemed"
	} else if !time.Now().Before(launch.ExpiresAt) {
		status = "expired"
	}
	return Values{"launchId": launch.ID, "status": status, "expiresAt": launch.ExpiresAt}, nil
}
