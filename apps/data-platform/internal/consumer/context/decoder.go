package contextconsumer

import (
	"fmt"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contract "gateai_aicp/packages/data-platform-contract"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func DecodeProcessRequest(data []byte) (domain.ProcessRequest, error) {
	envelope, err := contract.Decode(data)
	if err != nil {
		return domain.ProcessRequest{}, err
	}
	if envelope.Module != contextv1.ModuleContext {
		return domain.ProcessRequest{}, fmt.Errorf("unexpected module %q", envelope.Module)
	}
	if envelope.SchemaVersion != contextv1.SchemaVersion {
		return domain.ProcessRequest{}, fmt.Errorf("unsupported Context schema version %d", envelope.SchemaVersion)
	}
	payload, err := contract.DecodePayload[contextv1.Payload](envelope)
	if err != nil {
		return domain.ProcessRequest{}, err
	}
	if err := payload.Validate(); err != nil {
		return domain.ProcessRequest{}, err
	}
	objectType, objectID, err := contextv1.NormalizeFileObjectAlias(payload.ObjectType, payload.ObjectID)
	if err != nil {
		return domain.ProcessRequest{}, err
	}
	payload.ObjectType = objectType
	payload.ObjectID = objectID
	if err := validateEventType(envelope.EventType, payload.ObjectType); err != nil {
		return domain.ProcessRequest{}, err
	}
	trigger := domain.TriggerRealtime
	if payload.RetryCount > 0 {
		trigger = domain.TriggerRetry
	}
	return domain.ProcessRequest{
		Ref: domain.ObjectRef{
			NamespaceID: envelope.NamespaceID,
			SyncMode:    payload.SyncMode,
			ObjectType:  payload.ObjectType,
			ObjectID:    payload.ObjectID,
		},
		Trigger:    trigger,
		EventID:    envelope.EventID,
		TraceID:    envelope.TraceID,
		RetryCount: payload.RetryCount,
	}, nil
}

func validateEventType(eventType string, objectType contextv1.ObjectType) error {
	if eventType != contextv1.EventTypeSyncFile {
		return fmt.Errorf("unsupported Context event_type %q", eventType)
	}
	if !objectType.IsFileObject() {
		return fmt.Errorf("non-file object %q cannot use event_type %q", objectType, eventType)
	}
	return nil
}
