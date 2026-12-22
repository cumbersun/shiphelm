package domain

import "fmt"

type Stage string

const (
	StageValidateRequest Stage = "VALIDATE_REQUEST"
	StageLoadSource      Stage = "LOAD_SOURCE"
	StageInvalidate      Stage = "INVALIDATE"
	StageDownloadFile    Stage = "DOWNLOAD_FILE"
	StageParse           Stage = "PARSE"
	StageNormalize       Stage = "NORMALIZE"
	StageChunk           Stage = "CHUNK"
	StageWriteStaging    Stage = "WRITE_STAGING"
	StageVerifySource    Stage = "VERIFY_SOURCE"
	StageIndex           Stage = "INDEX"
	StagePublishReady    Stage = "PUBLISH_READY"
)

type ProcessingError struct {
	Stage       Stage
	Code        string
	Retryable   bool
	Unsupported bool
	Cause       error
}

func (e *ProcessingError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause == nil {
		return fmt.Sprintf("context processing failed at %s: %s", e.Stage, e.Code)
	}
	return fmt.Sprintf("context processing failed at %s: %s: %v", e.Stage, e.Code, e.Cause)
}

func (e *ProcessingError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}
