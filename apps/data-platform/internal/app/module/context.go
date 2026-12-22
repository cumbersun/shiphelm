package module

import (
	"gateai_aicp/apps/data-platform/internal/config"
	contextconsumer "gateai_aicp/apps/data-platform/internal/consumer/context"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/service"
	contextservice "gateai_aicp/apps/data-platform/internal/service/context"
	contextregistry "gateai_aicp/apps/data-platform/internal/service/context/registry"
)

type Context struct {
	Service  service.Service
	Consumer *contextconsumer.Module
}

type ContextOptions struct {
	Sources  *contextregistry.Registry
	Pipeline contextservice.Pipeline
	Stream   messagequeue.Stream
	Streams  contextconsumer.Streams
	Observer contextconsumer.Observer
}

func BuildContext(cfg config.ContextModuleConfig, opts ContextOptions) (Context, error) {
	sources := opts.Sources
	if sources == nil {
		sources = contextregistry.New()
	}
	contextService, err := contextservice.New(cfg.NamespaceID, sources, opts.Pipeline)
	if err != nil {
		return Context{}, err
	}
	var contextConsumer *contextconsumer.Module
	if len(opts.Streams.Files) > 0 || len(opts.Streams.Retries) > 0 || opts.Streams.Producer != nil {
		contextConsumer, err = contextconsumer.NewWithStreams(cfg, contextService, opts.Streams)
	} else {
		contextConsumer, err = contextconsumer.New(cfg, contextService, opts.Stream, opts.Observer)
	}
	if err != nil {
		return Context{}, err
	}
	return Context{Service: contextService, Consumer: contextConsumer}, nil
}
