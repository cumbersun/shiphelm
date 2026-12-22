package contextservice_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	s3store "gateai_aicp/apps/data-platform/internal/objectstorage/s3"
	contextservice "gateai_aicp/apps/data-platform/internal/service/context"
	contextcontent "gateai_aicp/apps/data-platform/internal/service/context/content"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextregistry "gateai_aicp/apps/data-platform/internal/service/context/registry"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type pipelineLoader struct {
	mu         sync.Mutex
	objectType contextv1.ObjectType
	snapshot   domain.FileSourceSnapshot
	loads      int
}

func (l *pipelineLoader) ObjectType() contextv1.ObjectType {
	if l.objectType.Valid() {
		return l.objectType
	}
	return contextv1.ObjectTaskArtifact
}
func (l *pipelineLoader) Load(context.Context, domain.ObjectRef) (domain.FileSourceSnapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loads++
	return l.snapshot, nil
}

type pipelineDownloader struct {
	path  string
	calls int
	err   error
}

type failingContentProcessor struct {
	err error
}

func (p failingContentProcessor) Process(context.Context, contextcontent.FileInput) (contextcontent.ProcessedDocument, error) {
	return contextcontent.ProcessedDocument{}, p.err
}

func (d *pipelineDownloader) Download(context.Context, s3store.ObjectRef) (*s3store.DownloadedFile, error) {
	d.calls++
	if d.err != nil {
		return nil, d.err
	}
	return &s3store.DownloadedFile{Path: d.path, ContentType: "text/markdown"}, nil
}

type memoryFileStore struct {
	parse      contextrepo.FileParse
	found      bool
	chunks     []contextrepo.FileChunk
	cleanupErr error
}

func (s *memoryFileStore) Get(context.Context, contextrepo.FileKey) (contextrepo.FileParse, bool, error) {
	return s.parse, s.found, nil
}

func (s *memoryFileStore) StartProcessing(_ context.Context, parse contextrepo.FileParse) (bool, error) {
	parse.ActiveParseID = s.parse.ActiveParseID
	parse.ChunkCount = s.parse.ChunkCount
	parse.LineCount = s.parse.LineCount
	parse.Status = contextrepo.FileStatusProcessing
	s.parse = parse
	s.found = true
	return true, nil
}

func (s *memoryFileStore) Publish(_ context.Context, parse contextrepo.FileParse, chunks []contextrepo.FileChunk) (bool, error) {
	if s.parse.SourceFingerprint != parse.SourceFingerprint || s.parse.ProcessingParseID != parse.ProcessingParseID {
		return false, nil
	}
	parse.Status = contextrepo.FileStatusReady
	parse.ActiveParseID = parse.ProcessingParseID
	parse.ProcessingParseID = ""
	parse.ChunkCount = len(chunks)
	s.parse = parse
	s.chunks = append([]contextrepo.FileChunk(nil), chunks...)
	return true, nil
}

func (s *memoryFileStore) MarkFailed(_ context.Context, _ contextrepo.FileKey, fingerprint, parseID string, status contextrepo.FileStatus, code, message string) (bool, error) {
	if s.parse.SourceFingerprint != fingerprint || s.parse.ProcessingParseID != parseID {
		return false, nil
	}
	s.parse.Status = status
	s.parse.ActiveParseID = ""
	s.parse.ProcessingParseID = ""
	s.parse.ChunkCount = 0
	s.parse.LineCount = 0
	s.parse.ErrorCode = code
	s.parse.ErrorMessage = message
	return true, nil
}

func (s *memoryFileStore) MarkDeleted(_ context.Context, key contextrepo.FileKey) error {
	s.parse = contextrepo.FileParse{NamespaceID: key.NamespaceID, SourceType: key.SourceType, SourceID: key.SourceID, Status: contextrepo.FileStatusDeleted}
	s.found = true
	return nil
}

func (s *memoryFileStore) DeleteInactiveChunks(_ context.Context, _ contextrepo.FileKey, activeParseID string) (int64, error) {
	if s.cleanupErr != nil {
		return 0, s.cleanupErr
	}
	kept := make([]contextrepo.FileChunk, 0, len(s.chunks))
	var deleted int64
	for _, chunk := range s.chunks {
		if activeParseID != "" && chunk.ParseID == activeParseID {
			kept = append(kept, chunk)
		} else {
			deleted++
		}
	}
	s.chunks = kept
	return deleted, nil
}

func TestFilePipelineCreatesChunksThenSkipsUnchangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(path, []byte("# 退款方案\n\n失败后进入补偿队列"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{snapshot: pipelineSnapshot("fingerprint-1")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	downloader := &pipelineDownloader{path: path}
	processor, err := contextcontent.NewProcessor(1024, contextcontent.DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := contextservice.NewFilePipeline(sources, store, downloader, processor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request := pipelineRequest()
	result, err := pipeline.Process(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeCreated || result.ChunksWritten == 0 || store.parse.Status != contextrepo.FileStatusReady {
		t.Fatalf("first result = %#v, parse = %#v", result, store.parse)
	}
	if len(store.chunks) == 0 || store.chunks[0].ContextSearch.Terms == "" {
		t.Fatalf("chunks = %#v", store.chunks)
	}
	result, err = pipeline.Process(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeUnchanged || downloader.calls != 1 {
		t.Fatalf("second result = %#v, downloads = %d", result, downloader.calls)
	}
}

func TestFilePipelineInvalidatesDeletedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(path, []byte("退款方案"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{snapshot: pipelineSnapshot("fingerprint-1")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	processor, err := contextcontent.NewProcessor(1024, contextcontent.DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := contextservice.NewFilePipeline(sources, store, &pipelineDownloader{path: path}, processor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pipeline.Process(context.Background(), pipelineRequest()); err != nil {
		t.Fatal(err)
	}
	loader.snapshot.Deleted = true
	result, err := pipeline.Process(context.Background(), pipelineRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeDeleted || store.parse.Status != contextrepo.FileStatusDeleted || len(store.chunks) != 0 {
		t.Fatalf("result = %#v, parse = %#v, chunks = %#v", result, store.parse, store.chunks)
	}
}

func TestFilePipelineProcessesRequirementAssetThroughSamePipeline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task-output.md")
	if err := os.WriteFile(path, []byte("任务生成的需求中间产物"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{objectType: contextv1.ObjectRequirementAsset, snapshot: pipelineSnapshot("asset-fingerprint-1")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	processor, err := contextcontent.NewProcessor(1024, contextcontent.DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := contextservice.NewFilePipeline(sources, store, &pipelineDownloader{path: path}, processor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request := pipelineRequest()
	request.Ref.ObjectType = contextv1.ObjectRequirementAsset
	request.Ref.ObjectID = "requirement-asset-1"
	result, err := pipeline.Process(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeCreated || len(store.chunks) == 0 ||
		store.chunks[0].SourceType != contextv1.ObjectRequirementAsset || store.chunks[0].RequirementID != "requirement-1" {
		t.Fatalf("result = %#v, chunks = %#v", result, store.chunks)
	}
}

func TestFilePipelineRemovesPreviouslyReadyChunksWhenSourceBecomesUnsupported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(path, []byte("退款方案"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{snapshot: pipelineSnapshot("fingerprint-1")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	processor, err := contextcontent.NewProcessor(1024, contextcontent.DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := contextservice.NewFilePipeline(sources, store, &pipelineDownloader{path: path}, processor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pipeline.Process(context.Background(), pipelineRequest()); err != nil {
		t.Fatal(err)
	}
	loader.snapshot = pipelineSnapshot("fingerprint-2")
	loader.snapshot.Unsupported = true
	loader.snapshot.BinaryRef = nil
	result, err := pipeline.Process(context.Background(), pipelineRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeUnsupported || store.parse.Status != contextrepo.FileStatusUnsupported ||
		store.parse.ActiveParseID != "" || len(store.chunks) != 0 {
		t.Fatalf("result = %#v, parse = %#v, chunks = %#v", result, store.parse, store.chunks)
	}
}

func TestFilePipelineMarksMissingLegacyOfficeConverterAsUnsupported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requirements.doc")
	if err := os.WriteFile(path, []byte("legacy-office"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{snapshot: pipelineSnapshot("legacy-office-fingerprint")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	pipeline, err := contextservice.NewFilePipeline(
		sources, store, &pipelineDownloader{path: path},
		failingContentProcessor{err: contextcontent.ErrOfficeUnavailable}, time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := pipeline.Process(context.Background(), pipelineRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != domain.OutcomeUnsupported || store.parse.Status != contextrepo.FileStatusUnsupported ||
		store.parse.ErrorCode != "FILE_CONTENT_UNSUPPORTED" {
		t.Fatalf("result = %#v, parse = %#v", result, store.parse)
	}
}

func TestFilePipelineReturnsRetryableErrorWhenChunkCleanupFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(path, []byte("退款方案"), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := &pipelineLoader{snapshot: pipelineSnapshot("fingerprint-1")}
	sources := contextregistry.New()
	if err := sources.Register(loader); err != nil {
		t.Fatal(err)
	}
	store := &memoryFileStore{}
	processor, err := contextcontent.NewProcessor(1024, contextcontent.DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := contextservice.NewFilePipeline(sources, store, &pipelineDownloader{path: path}, processor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pipeline.Process(context.Background(), pipelineRequest()); err != nil {
		t.Fatal(err)
	}
	store.cleanupErr = errors.New("cleanup unavailable")
	_, err = pipeline.Process(context.Background(), pipelineRequest())
	var processingErr *domain.ProcessingError
	if !errors.As(err, &processingErr) || processingErr.Code != "FILE_CHUNK_CLEANUP_FAILED" || !processingErr.Retryable {
		t.Fatalf("Process() error = %#v", err)
	}
}

func pipelineSnapshot(fingerprint string) domain.FileSourceSnapshot {
	return domain.FileSourceSnapshot{
		RequirementID: "requirement-1", StorageObjectID: "storage-1", Title: "退款方案", PathText: "spec.md",
		MIMEType: "text/markdown", SizeBytes: 0, Fingerprint: fingerprint,
		BinaryRef: &domain.BinaryRef{Provider: "s3", Bucket: "context", ObjectKey: "spec.md"},
	}
}

func pipelineRequest() domain.ProcessRequest {
	return domain.ProcessRequest{
		Ref: domain.ObjectRef{
			NamespaceID: "default", SyncMode: contextv1.SyncModeObjectDirty,
			ObjectType: contextv1.ObjectTaskArtifact, ObjectID: "artifact-1",
		},
		Trigger: domain.TriggerRealtime, EventID: "event-1",
	}
}
