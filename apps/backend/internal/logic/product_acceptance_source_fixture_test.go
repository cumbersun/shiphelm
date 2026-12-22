package logic

// Explicit source capture for legacy integration fixtures. Production source
// mutations must not invoke qualification outside the weekly freeze boundary.
import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func refreshProductAcceptanceSource(ctx context.Context, s *svc.ServiceContext, id string) error {
	if s == nil {
		return nil
	}
	return refreshProductAcceptanceSourceDB(ctx, s, s.DefaultDB, id)
}

func refreshProductAcceptanceSourceDB(ctx context.Context, s *svc.ServiceContext, db *gorm.DB, id string) error {
	if db == nil {
		return nil
	}
	if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil {
		return nil
	}
	conf := s.ConfPtr()
	snapshot, err := conf.ProductAcceptanceReview.Snapshot()
	if err != nil {
		return err
	}
	_, err = productacceptance.NewStore(db).RefreshRequirement(ctx, id, time.Now().UTC(), acceptanceSourceOptions(conf, snapshot))
	return err
}
