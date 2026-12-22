package contextservice

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	"gateai_aicp/apps/data-platform/internal/service/context/registry"
)

const ServiceName = "context"

type Service struct {
	namespaceID string
	sources     *registry.Registry
	pipeline    Pipeline
}

func New(namespaceID string, sources *registry.Registry, pipeline Pipeline) (*Service, error) {
	namespaceID = strings.TrimSpace(namespaceID)
	if namespaceID == "" {
		return nil, fmt.Errorf("Context namespace ID is required")
	}
	if sources == nil {
		sources = registry.New()
	}
	if pipeline == nil {
		pipeline = ScaffoldPipeline{}
	}
	return &Service{namespaceID: namespaceID, sources: sources, pipeline: pipeline}, nil
}

func (s *Service) Name() string { return ServiceName }

func (s *Service) Ready(context.Context) error {
	if s == nil || strings.TrimSpace(s.namespaceID) == "" || s.pipeline == nil || s.sources == nil {
		return fmt.Errorf("Context service is not initialized")
	}
	return nil
}

func (s *Service) Process(ctx context.Context, req domain.ProcessRequest) (domain.ProcessResult, error) {
	requestNamespaceID := strings.TrimSpace(req.Ref.NamespaceID)
	if requestNamespaceID == "" {
		req.Ref.NamespaceID = s.namespaceID
	} else if requestNamespaceID != s.namespaceID {
		return domain.ProcessResult{Ref: req.Ref}, &domain.ProcessingError{
			Stage:     domain.StageValidateRequest,
			Code:      "CONTEXT_NAMESPACE_MISMATCH",
			Retryable: false,
			Cause:     fmt.Errorf("request namespace %q does not match configured namespace %q", requestNamespaceID, s.namespaceID),
		}
	} else {
		req.Ref.NamespaceID = requestNamespaceID
	}
	return s.pipeline.Process(ctx, req)
}

func (s *Service) FileSourceCount() int {
	if s == nil || s.sources == nil {
		return 0
	}
	return s.sources.Count()
}
