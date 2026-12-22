package logic

import (
	"database/sql"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

// Ordinary saves reuse information-review classification columns without
// confirming a review or changing the requirement's original PRODUCT type.
func applyRequirementBasicFormPatch(row *model.Requirements, extra *lifecycleRequirementExtra, req *types.LifecyclePatchRequirementRequest) error {
	if req.FunctionalModule != nil {
		value := strings.TrimSpace(*req.FunctionalModule)
		if value == "" {
			return fmt.Errorf("functionalModule is required")
		}
		extra.FunctionalModule = value
	}
	if req.ClientTypes != nil {
		values := make([]string, len(*req.ClientTypes))
		for index, value := range *req.ClientTypes {
			values[index] = strings.TrimSpace(value)
		}
		if err := review.ValidateClientTypes(values); err != nil {
			return err
		}
		row.InfoReviewClientTypes = values
	}
	if req.Complexity != nil {
		value := strings.TrimSpace(*req.Complexity)
		if err := review.ValidateComplexity(value); err != nil {
			return err
		}
		row.InfoReviewComplexity = sql.NullString{String: value, Valid: true}
	}
	if req.RequirementType != nil {
		value := strings.TrimSpace(*req.RequirementType)
		if err := review.ValidateRequirementType(value); err != nil {
			return err
		}
		row.InfoReviewRequirementType = sql.NullString{String: value, Valid: true}
	}
	return nil
}
