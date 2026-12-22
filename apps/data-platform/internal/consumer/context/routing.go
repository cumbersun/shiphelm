package contextconsumer

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contract "gateai_aicp/packages/data-platform-contract"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

const (
	headerSourceTopic = "gateai-data-source-topic"
	headerFailedStage = "gateai-data-failed-stage"
	headerErrorCode   = "gateai-data-error-code"
	headerRetryCount  = "gateai-data-retry-count"
)

type failureDescription struct {
	Stage     string
	Code      string
	Retryable bool
}

func describeFailure(cause error) failureDescription {
	var processingError *domain.ProcessingError
	if errors.As(cause, &processingError) {
		return failureDescription{
			Stage:     string(processingError.Stage),
			Code:      strings.TrimSpace(processingError.Code),
			Retryable: processingError.Retryable,
		}
	}
	return failureDescription{
		Stage:     "PROCESS",
		Code:      "CONTEXT_PROCESSING_FAILED",
		Retryable: true,
	}
}

func invalidEventFailure() failureDescription {
	return failureDescription{
		Stage:     string(domain.StageValidateRequest),
		Code:      "CONTEXT_EVENT_INVALID",
		Retryable: false,
	}
}

func rewriteFailure(delivery messagequeue.Delivery, retryCount int, failure failureDescription) ([]byte, []byte, error) {
	envelope, err := contract.Decode(delivery.Value)
	if err != nil {
		return nil, nil, err
	}
	payload, err := contract.DecodePayload[contextv1.Payload](envelope)
	if err != nil {
		return nil, nil, err
	}
	payload.RetryCount = retryCount
	payload.FailedStage = failure.Stage
	payload.LastErrorCode = failure.Code
	envelope.Payload, err = json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	value, err := json.Marshal(envelope)
	if err != nil {
		return nil, nil, err
	}
	key := append([]byte(nil), delivery.Key...)
	if len(key) == 0 {
		// Keep retries for the same file binding on one partition even when an
		// upstream producer omitted the key. Event IDs are unique per mutation and
		// would allow retries for one file to be reordered across partitions.
		key = []byte(strings.Join([]string{
			strings.TrimSpace(envelope.NamespaceID),
			strings.TrimSpace(string(payload.ObjectType)),
			strings.TrimSpace(payload.ObjectID),
		}, "\x00"))
	}
	return value, key, nil
}

func failureHeaders(delivery messagequeue.Delivery, retryCount int, failure failureDescription) []messagequeue.Header {
	reserved := map[string]struct{}{
		headerSourceTopic: {},
		headerFailedStage: {},
		headerErrorCode:   {},
		headerRetryCount:  {},
	}
	headers := make([]messagequeue.Header, 0, len(delivery.Headers)+4)
	sourceTopic := ""
	for _, header := range delivery.Headers {
		if header.Key == headerSourceTopic && len(header.Value) > 0 {
			sourceTopic = string(header.Value)
		}
		if _, exists := reserved[header.Key]; !exists {
			headers = append(headers, header)
		}
	}
	if sourceTopic == "" {
		sourceTopic = delivery.Topic
		if sourceTopic == "" {
			sourceTopic = FileStreamName
		}
	}
	return append(headers,
		messagequeue.Header{Key: headerSourceTopic, Value: []byte(sourceTopic)},
		messagequeue.Header{Key: headerFailedStage, Value: []byte(failure.Stage)},
		messagequeue.Header{Key: headerErrorCode, Value: []byte(failure.Code)},
		messagequeue.Header{Key: headerRetryCount, Value: []byte(strconv.Itoa(retryCount))},
	)
}
