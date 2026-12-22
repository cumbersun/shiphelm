package contextservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	s3store "gateai_aicp/apps/data-platform/internal/objectstorage/s3"
	contextcontent "gateai_aicp/apps/data-platform/internal/service/context/content"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextregistry "gateai_aicp/apps/data-platform/internal/service/context/registry"
	contextsearch "gateai_aicp/apps/data-platform/internal/service/context/search"
)

type FileStore interface {
	Get(ctx context.Context, key contextrepo.FileKey) (contextrepo.FileParse, bool, error)
	StartProcessing(ctx context.Context, parse contextrepo.FileParse) (bool, error)
	Publish(ctx context.Context, parse contextrepo.FileParse, chunks []contextrepo.FileChunk) (bool, error)
	MarkFailed(ctx context.Context, key contextrepo.FileKey, fingerprint, parseID string, status contextrepo.FileStatus, code, message string) (bool, error)
	MarkDeleted(ctx context.Context, key contextrepo.FileKey) error
	DeleteInactiveChunks(ctx context.Context, key contextrepo.FileKey, activeParseID string) (int64, error)
}

type FileDownloader interface {
	Download(ctx context.Context, ref s3store.ObjectRef) (*s3store.DownloadedFile, error)
}

type FileContentProcessor interface {
	Process(ctx context.Context, input contextcontent.FileInput) (contextcontent.ProcessedDocument, error)
}

type FilePipeline struct {
	sources    *contextregistry.Registry
	store      FileStore
	downloader FileDownloader
	content    FileContentProcessor
	timeout    time.Duration
	locks      [256]sync.Mutex
}

func NewFilePipeline(sources *contextregistry.Registry, store FileStore, downloader FileDownloader, content FileContentProcessor, timeout time.Duration) (*FilePipeline, error) {
	if sources == nil || sources.Count() == 0 {
		return nil, fmt.Errorf("at least one Context file source is required")
	}
	if store == nil || downloader == nil || content == nil {
		return nil, fmt.Errorf("Context file store, downloader, and content processor are required")
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("Context file processing timeout must be positive")
	}
	return &FilePipeline{sources: sources, store: store, downloader: downloader, content: content, timeout: timeout}, nil
}

func (p *FilePipeline) Process(ctx context.Context, req domain.ProcessRequest) (result domain.ProcessResult, resultErr error) {
	startedAt := time.Now()
	defer func() { result.Duration = time.Since(startedAt) }()
	result.Ref = req.Ref
	if err := req.Validate(); err != nil {
		return result, processingError(domain.StageValidateRequest, "CONTEXT_REQUEST_INVALID", false, err)
	}
	key := contextrepo.FileKey{
		NamespaceID: req.Ref.NamespaceID, SourceType: req.Ref.ObjectType, SourceID: req.Ref.ObjectID,
	}
	lock := &p.locks[fileLockIndex(key)]
	lock.Lock()
	defer lock.Unlock()
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	loader, ok := p.sources.Get(req.Ref.ObjectType)
	if !ok {
		return result, processingError(domain.StageLoadSource, "FILE_SOURCE_NOT_REGISTERED", false, nil)
	}
	snapshot, err := loader.Load(ctx, req.Ref)
	if err != nil {
		return result, err
	}
	result.SourceFingerprint = snapshot.Fingerprint
	if snapshot.Deleted {
		if err := p.invalidate(ctx, key); err != nil {
			return result, processingError(domain.StageInvalidate, "FILE_INVALIDATE_FAILED", true, err)
		}
		result.Outcome = domain.OutcomeDeleted
		return result, nil
	}

	parse := newFileParse(key, snapshot)
	result.ParseID = parse.ProcessingParseID
	if snapshot.Unsupported || snapshot.BinaryRef == nil {
		if err := p.recordUnsupported(ctx, parse, "FILE_SOURCE_UNSUPPORTED", "file source is not a supported S3 object"); err != nil {
			return result, err
		}
		result.Outcome = domain.OutcomeUnsupported
		return result, nil
	}
	current, found, err := p.store.Get(ctx, key)
	if err != nil {
		return result, processingError(domain.StageIndex, "FILE_STATE_LOAD_FAILED", true, err)
	}
	if found && fileParseCurrent(current, parse) {
		result.Outcome = domain.OutcomeUnchanged
		result.ParseID = current.ActiveParseID
		result.ChunksWritten = current.ChunkCount
		if _, err := p.store.DeleteInactiveChunks(ctx, key, current.ActiveParseID); err != nil {
			return result, processingError(domain.StageIndex, "FILE_CHUNK_CLEANUP_FAILED", true, err)
		}
		return result, nil
	}
	claimed, err := p.store.StartProcessing(ctx, parse)
	if err != nil {
		return result, processingError(domain.StageWriteStaging, "FILE_PROCESSING_START_FAILED", true, err)
	}
	if !claimed {
		latest, latestFound, latestErr := p.store.Get(ctx, key)
		if latestErr != nil {
			return result, processingError(domain.StageIndex, "FILE_STATE_RELOAD_FAILED", true, latestErr)
		}
		if latestFound && fileParseCurrent(latest, parse) {
			result.Outcome = domain.OutcomeUnchanged
			result.ParseID = latest.ActiveParseID
			result.ChunksWritten = latest.ChunkCount
			if _, cleanupErr := p.store.DeleteInactiveChunks(ctx, key, latest.ActiveParseID); cleanupErr != nil {
				return result, processingError(domain.StageIndex, "FILE_CHUNK_CLEANUP_FAILED", true, cleanupErr)
			}
			return result, nil
		}
		return result, processingError(
			domain.StageWriteStaging,
			"FILE_PROCESSING_CLAIM_CONFLICT",
			true,
			fmt.Errorf("file processing claim was superseded"),
		)
	}

	downloaded, err := p.downloader.Download(ctx, s3store.ObjectRef{
		Bucket: snapshot.BinaryRef.Bucket, ObjectKey: snapshot.BinaryRef.ObjectKey,
		ExpectedSize: snapshot.SizeBytes, ExpectedChecksum: snapshot.BinaryRef.Checksum,
	})
	if err != nil {
		if errors.Is(err, s3store.ErrObjectTooLarge) || errors.Is(err, s3store.ErrUnsupportedChecksum) {
			if markErr := p.markTerminal(ctx, parse, contextrepo.FileStatusUnsupported, "FILE_DOWNLOAD_UNSUPPORTED", err); markErr != nil {
				return result, markErr
			}
			result.Outcome = domain.OutcomeUnsupported
			return result, nil
		}
		return result, p.fail(ctx, parse, domain.StageDownloadFile, "FILE_DOWNLOAD_FAILED", true, err)
	}
	defer downloaded.Cleanup()

	document, err := p.content.Process(ctx, contextcontent.FileInput{
		Path: downloaded.Path, FileName: firstNonEmpty(snapshot.PathText, snapshot.Title),
		Title: snapshot.Title, MIMEType: firstNonEmpty(snapshot.MIMEType, downloaded.ContentType),
	})
	if err != nil {
		if errors.Is(err, contextcontent.ErrUnsupportedFormat) || errors.Is(err, contextcontent.ErrInvalidText) ||
			errors.Is(err, contextcontent.ErrEmptyContent) || errors.Is(err, contextcontent.ErrFileTooLarge) ||
			errors.Is(err, contextcontent.ErrOCRUnavailable) || errors.Is(err, contextcontent.ErrOCRLimit) ||
			errors.Is(err, contextcontent.ErrOfficeUnavailable) {
			if markErr := p.markTerminal(ctx, parse, contextrepo.FileStatusUnsupported, "FILE_CONTENT_UNSUPPORTED", err); markErr != nil {
				return result, markErr
			}
			result.Outcome = domain.OutcomeUnsupported
			return result, nil
		}
		return result, p.fail(ctx, parse, domain.StageParse, "FILE_PARSE_FAILED", true, err)
	}

	latest, err := loader.Load(ctx, req.Ref)
	if err != nil {
		return result, p.fail(ctx, parse, domain.StageVerifySource, "FILE_SOURCE_VERIFY_FAILED", true, err)
	}
	if latest.Deleted {
		if err := p.invalidate(ctx, key); err != nil {
			return result, processingError(domain.StageInvalidate, "FILE_INVALIDATE_FAILED", true, err)
		}
		result.Outcome = domain.OutcomeDeleted
		return result, nil
	}
	if latest.Unsupported || latest.Fingerprint != snapshot.Fingerprint {
		if err := p.markTerminal(ctx, parse, contextrepo.FileStatusFailed, "FILE_STALE_DURING_PROCESSING", errors.New("file source changed during processing")); err != nil {
			return result, err
		}
		result.Outcome = domain.OutcomeStaleDuringProcessing
		return result, nil
	}

	parse.LineCount = document.LineCount
	chunks := make([]contextrepo.FileChunk, 0, len(document.Chunks))
	for index, chunk := range document.Chunks {
		chunks = append(chunks, contextrepo.FileChunk{
			NamespaceID: parse.NamespaceID, SourceType: parse.SourceType, SourceID: parse.SourceID,
			RequirementID: parse.RequirementID, ParseID: parse.ProcessingParseID, ChunkNo: index,
			Title: parse.Title, PathText: parse.PathText, Text: chunk.Text,
			StartLine: chunk.StartLine, EndLine: chunk.EndLine, LineMap: chunk.LineMap,
			PageStart: chunk.PageStart, PageEnd: chunk.PageEnd,
			SlideStart: chunk.SlideStart, SlideEnd: chunk.SlideEnd, SheetName: chunk.SheetName,
			ContextSearch: contextrepo.ChunkSearch{
				Terms: chunk.ContextSearchTerms, ExactTerms: chunk.ContextExactTerms,
				Version: document.TokenizerVersion, ExactVersion: contextsearch.ExactExtractorVersion,
			},
			SourceFingerprint: parse.SourceFingerprint,
			SourceCreatedAt:   parse.SourceCreatedAt,
		})
	}
	published, err := p.store.Publish(ctx, parse, chunks)
	if err != nil {
		return result, processingError(domain.StagePublishReady, "FILE_PUBLISH_FAILED", true, err)
	}
	if !published {
		result.Outcome = domain.OutcomeStaleDuringProcessing
		return result, nil
	}
	if _, err := p.store.DeleteInactiveChunks(ctx, key, parse.ProcessingParseID); err != nil {
		return result, processingError(domain.StageIndex, "FILE_CHUNK_CLEANUP_FAILED", true, err)
	}
	result.ChunksWritten = len(chunks)
	if !found || current.Status == contextrepo.FileStatusDeleted || current.ActiveParseID == "" {
		result.Outcome = domain.OutcomeCreated
	} else {
		result.Outcome = domain.OutcomeUpdated
	}
	return result, nil
}

func newFileParse(key contextrepo.FileKey, snapshot domain.FileSourceSnapshot) contextrepo.FileParse {
	parseID := deterministicParseID(key, snapshot.Fingerprint)
	return contextrepo.FileParse{
		NamespaceID: key.NamespaceID, SourceType: key.SourceType, SourceID: key.SourceID,
		RequirementID: snapshot.RequirementID, StorageObjectID: snapshot.StorageObjectID,
		SourceCreatedAt:   snapshot.CreatedAt,
		SourceFingerprint: snapshot.Fingerprint, Checksum: checksum(snapshot.BinaryRef),
		MIMEType: snapshot.MIMEType, SizeBytes: snapshot.SizeBytes, Title: snapshot.Title, PathText: snapshot.PathText,
		ProcessingParseID: parseID, ParserVersion: contextcontent.ParserVersion,
		NormalizerVersion: contextcontent.NormalizerVersion, TokenizerVersion: contextsearch.TokenizerVersion,
		ExactVersion: contextsearch.ExactExtractorVersion,
	}
}

func deterministicParseID(key contextrepo.FileKey, fingerprint string) string {
	value := strings.Join([]string{
		key.ID(), fingerprint, strconv.Itoa(contextcontent.ParserVersion),
		strconv.Itoa(contextcontent.NormalizerVersion), strconv.Itoa(contextsearch.TokenizerVersion),
	}, "\x00")
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func fileParseCurrent(current, wanted contextrepo.FileParse) bool {
	return current.Status == contextrepo.FileStatusReady && current.ActiveParseID != "" &&
		current.SourceFingerprint == wanted.SourceFingerprint && current.ParserVersion == wanted.ParserVersion &&
		current.NormalizerVersion == wanted.NormalizerVersion && current.TokenizerVersion == wanted.TokenizerVersion
}

func fileLockIndex(key contextrepo.FileKey) uint8 {
	sum := sha256.Sum256([]byte(key.ID()))
	return sum[0]
}

func (p *FilePipeline) invalidate(ctx context.Context, key contextrepo.FileKey) error {
	if err := p.store.MarkDeleted(ctx, key); err != nil {
		return err
	}
	_, err := p.store.DeleteInactiveChunks(ctx, key, "")
	return err
}

func (p *FilePipeline) recordUnsupported(ctx context.Context, parse contextrepo.FileParse, code, message string) error {
	claimed, err := p.store.StartProcessing(ctx, parse)
	if err != nil {
		return processingError(domain.StageWriteStaging, "FILE_PROCESSING_START_FAILED", true, err)
	}
	if !claimed {
		return processingError(
			domain.StageWriteStaging,
			"FILE_PROCESSING_CLAIM_CONFLICT",
			true,
			fmt.Errorf("file processing claim was superseded"),
		)
	}
	return p.markTerminal(ctx, parse, contextrepo.FileStatusUnsupported, code, errors.New(message))
}

func (p *FilePipeline) markTerminal(ctx context.Context, parse contextrepo.FileParse, status contextrepo.FileStatus, code string, cause error) error {
	matched, err := p.store.MarkFailed(ctx, parse.Key(), parse.SourceFingerprint, parse.ProcessingParseID, status, code, cause.Error())
	if err != nil {
		return processingError(domain.StageIndex, "FILE_TERMINAL_STATE_FAILED", true, errors.Join(cause, err))
	}
	if !matched {
		return processingError(domain.StageVerifySource, "FILE_TERMINAL_STATE_STALE", false, cause)
	}
	if _, err := p.store.DeleteInactiveChunks(ctx, parse.Key(), ""); err != nil {
		return processingError(domain.StageIndex, "FILE_CHUNK_CLEANUP_FAILED", true, errors.Join(cause, err))
	}
	return nil
}

func (p *FilePipeline) fail(ctx context.Context, parse contextrepo.FileParse, stage domain.Stage, code string, retryable bool, cause error) error {
	matched, markErr := p.store.MarkFailed(ctx, parse.Key(), parse.SourceFingerprint, parse.ProcessingParseID, contextrepo.FileStatusFailed, code, cause.Error())
	if markErr != nil || !matched {
		return processingError(stage, code, retryable, errors.Join(cause, markErr))
	}
	_, cleanupErr := p.store.DeleteInactiveChunks(ctx, parse.Key(), "")
	if cleanupErr != nil {
		return processingError(domain.StageIndex, "FILE_CHUNK_CLEANUP_FAILED", true, errors.Join(cause, cleanupErr))
	}
	return processingError(stage, code, retryable, cause)
}

func processingError(stage domain.Stage, code string, retryable bool, cause error) *domain.ProcessingError {
	return &domain.ProcessingError{Stage: stage, Code: code, Retryable: retryable, Cause: cause}
}

func checksum(ref *domain.BinaryRef) string {
	if ref == nil {
		return ""
	}
	return ref.Checksum
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
