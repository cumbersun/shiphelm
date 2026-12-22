package logic

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

// maxAbeeEvidenceFilesPerRun mirrors the ISH runtime: one run may reference at
// most this many original uploads (the client still sends them five per
// request). The runtime cannot open container formats, so evidence is always
// uploaded as the original files and never packed into an archive.
const maxAbeeEvidenceFilesPerRun = 20

func prepareAbeeEvidenceUploads(files []larkabee.UploadFile) ([]larkabee.UploadFile, error) {
	if len(files) > maxAbeeEvidenceFilesPerRun {
		return nil, fmt.Errorf("evidence has %d files; one run accepts at most %d", len(files), maxAbeeEvidenceFilesPerRun)
	}
	return files, nil
}
