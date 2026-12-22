package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/segmentio/kafka-go"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	nimbusStatusRetryBackoff = 2 * time.Second
	nimbusStatusStartOffset  = kafka.LastOffset
	nimbusStatusMaxAttempts  = 5
)

func StartNimbusStatusConsumer(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.NimbusIntegration.Kafka.Enabled {
		return
	}
	if svcCtx.DefaultDB == nil {
		logx.Severef("[nimbus-status] Kafka is enabled but database is not configured; consumer not started")
		return
	}
	kafkaConf := svcCtx.Config.NimbusIntegration.Kafka
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers: append([]string(nil), kafkaConf.Brokers...),
		GroupID: kafkaConf.GroupID(),
		Topic:   strings.TrimSpace(kafkaConf.Topic),
		Dialer: &kafka.Dialer{
			ClientID:  kafkaConf.ClientID(),
			Timeout:   10 * time.Second,
			DualStack: true,
		},
		QueueCapacity:         1,
		MinBytes:              1,
		MaxBytes:              1 << 20,
		MaxWait:               time.Second,
		CommitInterval:        0,
		WatchPartitionChanges: true,
		StartOffset:           nimbusStatusStartOffset, // new group starts at the log end; history is unused
		MaxAttempts:           5,
	})
	go func() {
		logx.Infof("[nimbus-status] consuming topic=%s group=%s client=%s", kafkaConf.Topic, kafkaConf.GroupID(), kafkaConf.ClientID())
		runNimbusStatusConsumer(ctx, svcCtx, reader)
	}()
}

func runNimbusStatusConsumer(ctx context.Context, svcCtx *svc.ServiceContext, reader *kafka.Reader) {
	if reader == nil {
		return
	}
	defer func() {
		if err := reader.Close(); err != nil {
			logx.Errorf("[nimbus-status] close reader: %v", err)
		}
	}()
	for {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logx.Errorf("[nimbus-status] fetch: %v", err)
			if !sleepNimbusStatusRetry(ctx) {
				return
			}
			continue
		}
		started := time.Now()
		attempt := 0
		for {
			attempt++
			messageContext := nimbusStatusMessageContext(message)
			result, retryable, processErr := consumeNimbusStatusValue(ctx, svcCtx, message.Key, message.Value)
			if retryable && attempt < nimbusStatusMaxAttempts {
				logx.Errorf("[nimbus-status] retry %s attempt=%d/%d err=%v", messageContext, attempt, nimbusStatusMaxAttempts, processErr)
				if !sleepNimbusStatusRetry(ctx) {
					return
				}
				continue
			}
			if processErr != nil {
				outcome := "drop"
				if retryable {
					outcome = "retry_exhausted"
				}
				// The offset is committed for both data errors and exhausted
				// infrastructure errors. Persist a diagnostic activity whenever
				// the message can be parsed, so a dropped record remains visible
				// from the business data instead of only from Kafka/GOP logs.
				if failureErr := recordNimbusConsumptionFailureActivity(ctx, svcCtx, message.Key, message.Value, processErr); failureErr != nil {
					logx.Errorf("[nimbus-status] failure_activity_write_failed %s err=%v", messageContext, failureErr)
				}
				logx.Errorf("[nimbus-status] %s %s attempts=%d elapsed=%s err=%v", outcome, messageContext, attempt, time.Since(started), processErr)
			} else {
				outcome := "processed"
				if result != nil {
					outcome = result.Result
				}
				logx.Infof("[nimbus-status] processed %s result=%s elapsed=%s", messageContext, outcome, time.Since(started))
			}
			break
		}
		if err := reader.CommitMessages(ctx, message); err != nil {
			if ctx.Err() != nil {
				return
			}
			logx.Errorf("[nimbus-status] commit: %v", err)
		}
	}
}

// recordNimbusConsumptionFailureActivity writes the failure disclosure after
// the failed Kafka transaction has ended. It uses a separate transaction so a
// bad Nimbus state cannot hide the diagnostic activity with the rollback.
func recordNimbusConsumptionFailureActivity(ctx context.Context, svcCtx *svc.ServiceContext, key, value []byte, cause error) error {
	command, err := parseNimbusKafkaMessage(key, value)
	if err != nil {
		return err
	}
	return enqueueNimbusConsumptionFailureActivity(ctx, svcCtx, command, cause)
}

// nimbusStatusMessageContext identifies one Kafka record without logging its
// payload. It is intentionally stable so GOP queries can correlate retries,
// drops, and successful processing by partition/offset and business identity.
func nimbusStatusMessageContext(message kafka.Message) string {
	command, err := parseNimbusKafkaMessage(message.Key, message.Value)
	if err != nil {
		return fmt.Sprintf("partition=%d offset=%d key=%q parse_status=error", message.Partition, message.Offset, strings.TrimSpace(string(message.Key)))
	}
	return fmt.Sprintf("partition=%d offset=%d ticket=%s object_type=%s object_id=%s task_id=%s status=%s", message.Partition, message.Offset, command.TicketNo, command.ObjectType, command.ObjectID, command.TaskID, command.Status)
}

func consumeNimbusStatusValue(ctx context.Context, svcCtx *svc.ServiceContext, key, value []byte) (*types.NimbusCallbackResult, bool, error) {
	command, err := parseNimbusKafkaMessage(key, value)
	if err != nil {
		return nil, false, err
	}
	result, err := NewNimbusIntegrationService(ctx, svcCtx).ApplyReleaseStatus(command)
	if err != nil {
		return result, nimbusStatusRetryable(err), err
	}
	return result, false, nil
}

func nimbusStatusRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNimbusInvalidRequest) ||
		errors.Is(err, ErrNimbusAssociationConflict) ||
		errors.Is(err, ErrNimbusStatusConflict) ||
		errors.Is(err, ErrNimbusObjectNotFound) {
		return false
	}
	return true
}

func nimbusStatusLogTicket(result *types.NimbusCallbackResult, key []byte) string {
	if result != nil && strings.TrimSpace(result.TicketNo) != "" {
		return result.TicketNo
	}
	if ticket := strings.TrimSpace(string(key)); ticket != "" {
		return ticket
	}
	return "-"
}

func sleepNimbusStatusRetry(ctx context.Context) bool {
	timer := time.NewTimer(nimbusStatusRetryBackoff)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
