package contextservice

import (
	"context"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
)

type Pipeline interface {
	Process(ctx context.Context, req domain.ProcessRequest) (domain.ProcessResult, error)
}

// ScaffoldPipeline keeps the application boundary executable before source
// repositories and projection stores land in the next milestone.
type ScaffoldPipeline struct{}

func (ScaffoldPipeline) Process(_ context.Context, req domain.ProcessRequest) (domain.ProcessResult, error) {
	if err := req.Validate(); err != nil {
		return domain.ProcessResult{}, &domain.ProcessingError{
			Stage:     domain.StageValidateRequest,
			Code:      "CONTEXT_REQUEST_INVALID",
			Retryable: false,
			Cause:     err,
		}
	}
	return domain.ProcessResult{}, &domain.ProcessingError{
		Stage:     domain.StageLoadSource,
		Code:      "CONTEXT_PIPELINE_NOT_IMPLEMENTED",
		Retryable: false,
	}
}
