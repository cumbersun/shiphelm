package contextrepo

import (
	"strings"
	"testing"

	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func TestFileKeyIDIsStableAndSourceSpecific(t *testing.T) {
	one := FileKey{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "artifact-1"}
	two := FileKey{NamespaceID: "default", SourceType: contextv1.ObjectRequirementAsset, SourceID: "artifact-1"}
	if err := one.Validate(); err != nil {
		t.Fatal(err)
	}
	if one.ID() == "" || one.ID() != one.ID() || one.ID() == two.ID() {
		t.Fatalf("unexpected deterministic IDs: one=%q two=%q", one.ID(), two.ID())
	}
}

func TestValidatePublishAllowsLineGapsButRejectsBackwardsRanges(t *testing.T) {
	parse := FileParse{
		NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "artifact-1",
		SourceFingerprint: "fingerprint", ProcessingParseID: "parse-1",
		ParserVersion: 1, NormalizerVersion: 1, TokenizerVersion: 1,
	}
	chunks := []FileChunk{
		{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "artifact-1", ParseID: "parse-1", ChunkNo: 0, Text: "line 1", StartLine: 1, EndLine: 1, LineMap: []int{1}, ContextSearch: ChunkSearch{Version: 1}, SourceFingerprint: "fingerprint"},
		{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "artifact-1", ParseID: "parse-1", ChunkNo: 1, Text: "line 3", StartLine: 3, EndLine: 3, LineMap: []int{3}, ContextSearch: ChunkSearch{Version: 1}, SourceFingerprint: "fingerprint"},
	}
	if err := validatePublish(parse, chunks); err != nil {
		t.Fatalf("validatePublish() gap error = %v", err)
	}
	chunks[0].Text = "line 1\nline 3"
	chunks[0].EndLine = 3
	chunks[0].LineMap = []int{1, 3}
	chunks[1].StartLine = 2
	chunks[1].EndLine = 2
	chunks[1].LineMap = []int{2}
	if err := validatePublish(parse, chunks); err == nil || !strings.Contains(err.Error(), "moves backwards") {
		t.Fatalf("validatePublish() error = %v", err)
	}
}

func TestChunkIDSortsBySequence(t *testing.T) {
	if !(ChunkID("parse", 2) < ChunkID("parse", 10)) {
		t.Fatalf("chunk IDs do not preserve sequence: %q %q", ChunkID("parse", 2), ChunkID("parse", 10))
	}
}
