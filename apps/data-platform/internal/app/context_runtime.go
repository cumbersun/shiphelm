package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/data-platform/internal/app/module"
	"gateai_aicp/apps/data-platform/internal/config"
	contextconsumer "gateai_aicp/apps/data-platform/internal/consumer/context"
	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	contextmongorepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	postgresconnection "gateai_aicp/apps/data-platform/internal/database/postgres/connection"
	contextpostgresrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	s3store "gateai_aicp/apps/data-platform/internal/objectstorage/s3"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	contextservice "gateai_aicp/apps/data-platform/internal/service/context"
	contextcontent "gateai_aicp/apps/data-platform/internal/service/context/content"
	contexthandler "gateai_aicp/apps/data-platform/internal/service/context/handler"
	contextregistry "gateai_aicp/apps/data-platform/internal/service/context/registry"
)

func buildContextRuntime(ctx context.Context, cfg config.Config, dependencies *Dependencies) (module.ContextOptions, *messagequeue.MockKafka, error) {
	runtime, err := buildContextFileRuntime(ctx, cfg, dependencies)
	if err != nil {
		return module.ContextOptions{}, nil, err
	}
	baseOptions := module.ContextOptions{
		Sources: runtime.Sources, Pipeline: runtime.Pipeline, Observer: dependencies.Metrics,
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Modules.Context.Consumer.Driver)) {
	case "mock":
		mockKafka, err := messagequeue.NewMockKafka(cfg.Platform.DefaultWorkers.QueueSize)
		if err != nil {
			return module.ContextOptions{}, nil, err
		}
		baseOptions.Stream = mockKafka
		return baseOptions, mockKafka, nil
	case "kafka":
		streams, err := buildContextKafkaStreams(cfg)
		if err != nil {
			return module.ContextOptions{}, nil, err
		}
		baseOptions.Streams = streams
		baseOptions.Streams.Observer = dependencies.Metrics
		log.Printf("Context Kafka runtime initialized: file_streams=%d retry_streams=%d retry_dlq_producer=true",
			len(streams.Files), len(streams.Retries))
		return baseOptions, nil, nil
	default:
		return module.ContextOptions{}, nil, fmt.Errorf("unsupported Context consumer driver %q", cfg.Modules.Context.Consumer.Driver)
	}
}

func buildContextKafkaStreams(cfg config.Config) (contextconsumer.Streams, error) {
	consumerConfig := cfg.Modules.Context.Consumer
	retryGroup := strings.TrimSpace(consumerConfig.RetryGroup)
	if retryGroup == "" {
		retryGroup = strings.TrimSpace(consumerConfig.FileGroup) + "-retry"
	}
	streams := contextconsumer.Streams{}
	closeOnError := func(cause error) (contextconsumer.Streams, error) {
		var closeErr error
		for _, stream := range append(append([]messagequeue.Stream(nil), streams.Files...), streams.Retries...) {
			closeErr = errors.Join(closeErr, stream.Close())
		}
		if streams.Producer != nil {
			closeErr = errors.Join(closeErr, streams.Producer.Close())
		}
		return contextconsumer.Streams{}, errors.Join(cause, closeErr)
	}
	for worker := 0; worker < cfg.Modules.Context.Workers.FileConcurrency; worker++ {
		stream, err := messagequeue.NewKafkaStream(messagequeue.KafkaStreamConfig{
			Brokers: cfg.Platform.Kafka.Brokers,
			Topic:   consumerConfig.FileTopic,
			GroupID: consumerConfig.FileGroup,
		})
		if err != nil {
			return closeOnError(fmt.Errorf("create Context file Kafka stream %d: %w", worker, err))
		}
		streams.Files = append(streams.Files, stream)
	}
	for worker := 0; worker < cfg.Modules.Context.Workers.RetryConcurrency; worker++ {
		stream, err := messagequeue.NewKafkaStream(messagequeue.KafkaStreamConfig{
			Brokers: cfg.Platform.Kafka.Brokers,
			Topic:   consumerConfig.FileRetryTopic,
			GroupID: retryGroup,
		})
		if err != nil {
			return closeOnError(fmt.Errorf("create Context retry Kafka stream %d: %w", worker, err))
		}
		streams.Retries = append(streams.Retries, stream)
	}
	producer, err := messagequeue.NewKafkaProducer(
		cfg.Platform.Kafka.Brokers,
		consumerConfig.FileRetryTopic,
		consumerConfig.DLQTopic,
	)
	if err != nil {
		return closeOnError(fmt.Errorf("create Context retry/DLQ Kafka producer: %w", err))
	}
	streams.Producer = producer
	return streams, nil
}

type ContextFileRuntime struct {
	Sources             *contextregistry.Registry
	Pipeline            *contextservice.FilePipeline
	Store               *contextmongorepo.FileRepository
	TaskArtifacts       *contextpostgresrepo.TaskArtifactRepository
	RequirementAssets   *contextpostgresrepo.RequirementAssetRepository
	ActivityAttachments *contextpostgresrepo.ActivityAttachmentRepository
	dependencies        *Dependencies
}

func NewContextFileRuntime(ctx context.Context, cfg config.Config) (*ContextFileRuntime, error) {
	dependencies := &Dependencies{}
	runtime, err := buildContextFileRuntime(ctx, cfg, dependencies)
	if err != nil {
		_ = dependencies.Close(context.Background())
		return nil, err
	}
	runtime.dependencies = dependencies
	return runtime, nil
}

func (r *ContextFileRuntime) Close(ctx context.Context) error {
	if r == nil || r.dependencies == nil {
		return nil
	}
	return r.dependencies.Close(ctx)
}

func (r *ContextFileRuntime) ListActiveTaskArtifactFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if r == nil || r.TaskArtifacts == nil {
		return nil, fmt.Errorf("task artifact scanner is not initialized")
	}
	return r.TaskArtifacts.ListActiveTaskArtifactFileIDs(ctx, afterID, limit)
}

func (r *ContextFileRuntime) ListActiveRequirementAssetFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if r == nil || r.RequirementAssets == nil {
		return nil, fmt.Errorf("requirement asset scanner is not initialized")
	}
	return r.RequirementAssets.ListActiveRequirementAssetFileIDs(ctx, afterID, limit)
}

func (r *ContextFileRuntime) ListActiveActivityAttachmentFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if r == nil || r.ActivityAttachments == nil {
		return nil, fmt.Errorf("activity attachment scanner is not initialized")
	}
	return r.ActivityAttachments.ListActiveActivityAttachmentFileIDs(ctx, afterID, limit)
}

func buildContextFileRuntime(ctx context.Context, cfg config.Config, dependencies *Dependencies) (*ContextFileRuntime, error) {
	if dependencies == nil {
		return nil, fmt.Errorf("Context runtime dependencies are required")
	}
	if !cfg.Platform.Mongo.Enabled {
		return nil, fmt.Errorf("MongoDB must be enabled for Context file processing")
	}
	if !cfg.Platform.ObjectStorage.Enabled {
		return nil, fmt.Errorf("object storage must be enabled for Context file processing")
	}
	log.Printf("initializing Context file runtime: mongo_database=%q object_storage_region=%q ocr_enabled=%t",
		cfg.Platform.Mongo.Database, cfg.Platform.ObjectStorage.Region, cfg.Platform.Parser.OCR.Enabled)

	postgresClient, err := postgresconnection.Connect(ctx, cfg.Platform.Postgres)
	if err != nil {
		return nil, err
	}
	dependencies.Postgres = postgresClient
	log.Printf("Context PostgreSQL source connected")
	mongoClient, err := mongoconnection.Connect(ctx, cfg.Platform.Mongo)
	if err != nil {
		return nil, err
	}
	dependencies.MongoDB = mongoClient
	log.Printf("Context MongoDB connected: database=%q", cfg.Platform.Mongo.Database)
	if err := contextmongorepo.EnsureFileIndexes(ctx, mongoClient.Database()); err != nil {
		return nil, err
	}
	log.Printf("Context MongoDB file indexes ready")

	taskArtifacts, err := contextpostgresrepo.NewTaskArtifactRepository(postgresClient.DB())
	if err != nil {
		return nil, err
	}
	requirementAssets, err := contextpostgresrepo.NewRequirementAssetRepository(postgresClient.DB())
	if err != nil {
		return nil, err
	}
	activityAttachments, err := contextpostgresrepo.NewActivityAttachmentRepository(postgresClient.DB(), mongoClient.Database())
	if err != nil {
		return nil, err
	}
	fileStore, err := contextmongorepo.NewFileRepository(mongoClient.Database())
	if err != nil {
		return nil, err
	}
	downloader, err := s3store.NewDownloader(ctx, cfg.Platform.ObjectStorage, s3store.Options{
		MaxFileBytes: cfg.Platform.Parser.MaxFileBytes, TempDir: cfg.Platform.Parser.TempDir,
	})
	if err != nil {
		return nil, err
	}
	log.Printf("Context object storage downloader initialized: region=%q endpoint_configured=%t",
		cfg.Platform.ObjectStorage.Region, strings.TrimSpace(cfg.Platform.ObjectStorage.Endpoint) != "")
	var ocr contextcontent.OCRExtractor
	if cfg.Platform.Parser.OCR.Enabled {
		ocr, err = contextcontent.NewCommandOCR(contextcontent.CommandOCROptions{
			TesseractPath: cfg.Platform.Parser.OCR.TesseractPath, PDFToPPMPath: cfg.Platform.Parser.OCR.PDFToPPMPath,
			RSVGConvertPath: cfg.Platform.Parser.OCR.RSVGConvertPath, AVIFDecPath: cfg.Platform.Parser.OCR.AVIFDecPath,
			Languages: cfg.Platform.Parser.OCR.Languages, PageSegMode: cfg.Platform.Parser.OCR.PageSegMode,
			MaxPages: cfg.Platform.Parser.OCR.MaxPages, DPI: cfg.Platform.Parser.OCR.DPI,
			MaxOutputBytes: cfg.Platform.Parser.OCR.MaxOutputBytes, TempDir: cfg.Platform.Parser.TempDir,
		})
		if err != nil {
			return nil, err
		}
	}
	office := contextcontent.NewCommandOfficeConverter(contextcontent.CommandOfficeOptions{
		LibreOfficePath: cfg.Platform.Parser.LegacyOffice.LibreOfficePath, TempDir: cfg.Platform.Parser.TempDir,
	})
	processor, err := contextcontent.NewProcessorWithDependencies(cfg.Platform.Parser.MaxFileBytes, contextcontent.ChunkOptions{
		MaxRunes: cfg.Platform.Parser.ChunkMaxRunes, MaxLines: cfg.Platform.Parser.ChunkMaxLines,
	}, contextcontent.ProcessorDependencies{OCR: ocr, Office: office})
	if err != nil {
		return nil, err
	}
	sources := contextregistry.New()
	if err := sources.Register(contexthandler.NewTaskArtifact(taskArtifacts)); err != nil {
		return nil, err
	}
	if err := sources.Register(contexthandler.NewRequirementAsset(requirementAssets)); err != nil {
		return nil, err
	}
	if err := sources.Register(contexthandler.NewActivityAttachment(activityAttachments)); err != nil {
		return nil, err
	}
	processTimeout, err := time.ParseDuration(cfg.Platform.Parser.Timeout)
	if err != nil {
		return nil, err
	}
	pipeline, err := contextservice.NewFilePipeline(sources, fileStore, downloader, processor, processTimeout)
	if err != nil {
		return nil, err
	}
	log.Printf("Context file pipeline initialized: parser_timeout=%q max_file_bytes=%d chunk_max_runes=%d chunk_max_lines=%d",
		cfg.Platform.Parser.Timeout, cfg.Platform.Parser.MaxFileBytes,
		cfg.Platform.Parser.ChunkMaxRunes, cfg.Platform.Parser.ChunkMaxLines)
	return &ContextFileRuntime{
		Sources: sources, Pipeline: pipeline, Store: fileStore,
		TaskArtifacts: taskArtifacts, RequirementAssets: requirementAssets, ActivityAttachments: activityAttachments,
	}, nil
}
