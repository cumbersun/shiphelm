package review

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestCollaborationCollectionsAreIndependentFromQuality(t *testing.T) {
	t.Parallel()
	if CollaborationUnitsCollection == QualityUnitsCollection || CollaborationRoundsCollection == QualityRoundsCollection {
		t.Fatal("collaboration mongo collections must not reuse quality review collections")
	}
	if CollaborationUnitsCollection != "ai_collaboration_assessment_units" {
		t.Fatalf("units collection = %q", CollaborationUnitsCollection)
	}
	if CollaborationRoundsCollection != "ai_collaboration_assessment_rounds" {
		t.Fatalf("rounds collection = %q", CollaborationRoundsCollection)
	}
}

func TestCollaborationUnitIndexesRequireUniqueReviewAndSourceVersion(t *testing.T) {
	t.Parallel()
	if !hasUniqueIndex(collaborationUnitIndexModels(), bson.D{{Key: "reviewWorkItemId", Value: 1}}) {
		t.Fatal("reviewWorkItemId must be unique")
	}
	if !hasUniqueIndex(collaborationUnitIndexModels(), bson.D{{Key: "sourceWorkItemId", Value: 1}, {Key: "sourceCompletionVersion", Value: 1}}) {
		t.Fatal("sourceWorkItemId+sourceCompletionVersion must be unique")
	}
}

func TestCollaborationRoundIndexes(t *testing.T) {
	t.Parallel()
	models := collaborationRoundIndexModels()
	if !hasUniqueIndex(models, bson.D{{Key: "roundId", Value: 1}}) {
		t.Fatal("roundId must be unique")
	}
	if !hasUniqueIndex(models, bson.D{{Key: "unitId", Value: 1}, {Key: "roundNo", Value: 1}}) {
		t.Fatal("unitId+roundNo must be unique")
	}
}

func TestCollaborationReviewExtraProjection(t *testing.T) {
	t.Parallel()
	extra := CollaborationReviewExtra()
	if extra.Review.ReviewType != TypeRequirementCollaborationAssessment {
		t.Fatalf("reviewType = %q", extra.Review.ReviewType)
	}
	if extra.Review.DisplayInFlow != true {
		t.Fatal("displayInFlow must be true")
	}
	if extra.Review.BlocksNextNode {
		t.Fatal("blocksNextNode must be false")
	}
	if TypeRequirementCollaborationAssessment != "REQUIREMENT_COLLABORATION_ASSESSMENT" {
		t.Fatalf("review type constant drifted: %q", TypeRequirementCollaborationAssessment)
	}
}

func hasUniqueIndex(models []mongoIndexView, keys bson.D) bool {
	for _, model := range models {
		if !model.Unique {
			continue
		}
		if len(model.Keys) != len(keys) {
			continue
		}
		match := true
		for i := range keys {
			if model.Keys[i].Key != keys[i].Key || model.Keys[i].Value != keys[i].Value {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
