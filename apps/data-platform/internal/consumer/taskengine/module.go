package taskengineconsumer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	taskengineservice "gateai_aicp/apps/data-platform/internal/service/taskengine"
	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
	"github.com/robfig/cron/v3"
)

const ConsumerName = "task-engine"

type Module struct {
	config    config.TaskEngineModuleConfig
	service   *taskengineservice.Service
	streams   []messagequeue.Stream
	producer  messagequeue.Producer
	running   atomic.Bool
	cancel    context.CancelFunc
	wait      sync.WaitGroup
	failures  chan error
	scheduler *cron.Cron
	dailyScan *dailyScanRunner
}

func New(config config.TaskEngineModuleConfig, service *taskengineservice.Service, streams []messagequeue.Stream, producer messagequeue.Producer, dailyScanLock scanlock.Provider) (*Module, error) {
	if service == nil {
		return nil, errors.New("TaskEngine service is required")
	}
	if config.Consumer.Enabled && len(streams) == 0 {
		return nil, errors.New("TaskEngine message streams are required")
	}
	if config.Consumer.Enabled && producer == nil {
		return nil, errors.New("TaskEngine DLQ producer is required")
	}
	if dailyScanLock == nil {
		return nil, errors.New("TaskEngine daily scan Redis lock is required")
	}
	return &Module{
		config: config, service: service, streams: streams, producer: producer, failures: make(chan error, 1),
		dailyScan: newDailyScanRunner(config.Schedule, service, dailyScanLock),
	}, nil
}

func (module *Module) Name() string { return ConsumerName }

func (module *Module) Errors() <-chan error { return module.failures }

func (module *Module) Ready(ctx context.Context) error {
	if err := module.service.Ready(ctx); err != nil {
		return err
	}
	for _, stream := range module.streams {
		if err := stream.Ready(ctx); err != nil {
			return err
		}
	}
	if module.producer != nil {
		return module.producer.Ready(ctx)
	}
	return nil
}

func (module *Module) Start(ctx context.Context) error {
	if err := module.Ready(ctx); err != nil {
		return err
	}
	workerContext, cancel := context.WithCancel(ctx)
	scheduler, err := newDailyScanScheduler(
		module.config.Schedule,
		func() { module.runCronDailyScan(workerContext) },
		func() { module.runRecoveryDailyScan(workerContext) },
	)
	if err != nil {
		cancel()
		return err
	}
	module.cancel = cancel
	module.scheduler = scheduler
	module.dailyScan.Start(workerContext)
	module.running.Store(true)
	for index, stream := range module.streams {
		module.wait.Add(1)
		go module.consume(workerContext, fmt.Sprintf("consumer-%d", index+1), stream)
	}
	for index := 0; index < module.config.Workers.Concurrency; index++ {
		module.wait.Add(1)
		go module.work(workerContext, fmt.Sprintf("task-engine-%d", index+1))
	}
	module.runRecoveryDailyScan(workerContext)
	scheduler.Start()
	return nil
}

func (module *Module) consume(ctx context.Context, workerID string, stream messagequeue.Stream) {
	defer module.wait.Done()
	for {
		delivery, err := stream.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, messagequeue.ErrStreamClosed) {
				return
			}
			module.fail(fmt.Errorf("%s receive: %w", workerID, err))
			return
		}
		if err := module.consumeDelivery(ctx, delivery); err != nil {
			module.fail(fmt.Errorf("%s persist event: %w", workerID, err))
			return
		}
	}
}

// consumeDelivery 在事件可靠落库后 ACK，不等待 LLM 或结果回写完成。
// 非法事件仅在死信消息发布成功后 ACK，避免死信发布失败时丢失原始消息。
func (module *Module) consumeDelivery(ctx context.Context, delivery messagequeue.Delivery) error {
	event, err := taskenginev1.DecodeEvent(delivery.Value)
	if err != nil {
		if module.producer == nil {
			return delivery.Reject(err)
		}
		if publishErr := module.producer.Send(ctx, messagequeue.Message{
			Topic: module.config.Consumer.DLQTopic, Key: delivery.Key, Value: delivery.Value,
			Headers: append(delivery.Headers, messagequeue.Header{Key: "x-error-code", Value: []byte("INVALID_EVENT")}),
		}); publishErr != nil {
			return delivery.Reject(publishErr)
		}
		return delivery.Ack()
	}
	headers := make(map[string]string, len(delivery.Headers))
	for _, header := range delivery.Headers {
		headers[header.Key] = string(header.Value)
	}
	if _, err := module.service.IngestEvent(ctx, event, headers); err != nil {
		return delivery.Reject(err)
	}
	return delivery.Ack()
}

func (module *Module) work(ctx context.Context, workerID string) {
	defer module.wait.Done()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		worked, err := module.service.RunOneAI(ctx, workerID)
		if err != nil {
			log.Printf("TaskEngine AI worker %s: %v", workerID, err)
		}
		calculated, err := module.service.RunOneCalculation(ctx, workerID)
		if err != nil {
			log.Printf("TaskEngine calculation worker %s: %v", workerID, err)
		}
		if worked || calculated {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (module *Module) runCronDailyScan(ctx context.Context) {
	_, err := module.dailyScan.TriggerCron(ctx)
	if err != nil && ctx.Err() == nil {
		log.Printf("TaskEngine cron daily scanner: %v", err)
	}
}

func (module *Module) runRecoveryDailyScan(ctx context.Context) {
	_, err := module.dailyScan.TriggerRecovery(ctx)
	if err != nil && ctx.Err() == nil {
		log.Printf("TaskEngine recovery daily scanner: %v", err)
	}
}

// TriggerDailyScan is the HTTP boundary. It only acquires the Redis lock and
// launches a tracked background worker; pagination never blocks the request.
func (module *Module) TriggerDailyScan(ctx context.Context) (bool, error) {
	if module.dailyScan == nil {
		return false, errors.New("TaskEngine daily scan runner is not configured")
	}
	return module.dailyScan.TriggerManual(ctx)
}

func (module *Module) fail(err error) {
	module.running.Store(false)
	select {
	case module.failures <- err:
	default:
	}
	if module.cancel != nil {
		module.cancel()
	}
}

func (module *Module) Stop(ctx context.Context) error {
	module.running.Store(false)
	if module.cancel != nil {
		module.cancel()
	}
	var schedulerStop context.Context
	if module.scheduler != nil {
		schedulerStop = module.scheduler.Stop()
	}
	var dailyScanErr error
	if module.dailyScan != nil {
		dailyScanErr = module.dailyScan.Stop(ctx)
	}
	var closeErr error
	for _, stream := range module.streams {
		closeErr = errors.Join(closeErr, stream.Close())
	}
	if module.producer != nil {
		closeErr = errors.Join(closeErr, module.producer.Close())
	}
	done := make(chan struct{})
	go func() {
		module.wait.Wait()
		if schedulerStop != nil {
			<-schedulerStop.Done()
		}
		close(done)
	}()
	select {
	case <-ctx.Done():
		return errors.Join(closeErr, dailyScanErr, ctx.Err())
	case <-done:
		return errors.Join(closeErr, dailyScanErr)
	}
}

func HeaderValue(headers []messagequeue.Header, key string) string {
	for _, header := range headers {
		if strings.EqualFold(header.Key, key) {
			return string(header.Value)
		}
	}
	return ""
}
