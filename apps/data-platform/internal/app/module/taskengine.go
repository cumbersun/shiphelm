package module

import (
	"gateai_aicp/apps/data-platform/internal/config"
	taskengineconsumer "gateai_aicp/apps/data-platform/internal/consumer/taskengine"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	taskengineservice "gateai_aicp/apps/data-platform/internal/service/taskengine"
)

type TaskEngine struct {
	Service  *taskengineservice.Service
	Consumer *taskengineconsumer.Module
}

func BuildTaskEngine(config config.TaskEngineModuleConfig, service *taskengineservice.Service, streams []messagequeue.Stream, producer messagequeue.Producer, dailyScanLock scanlock.Provider) (TaskEngine, error) {
	consumer, err := taskengineconsumer.New(config, service, streams, producer, dailyScanLock)
	if err != nil {
		return TaskEngine{}, err
	}
	return TaskEngine{Service: service, Consumer: consumer}, nil
}
