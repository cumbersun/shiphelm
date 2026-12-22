package logic

import (
	"reflect"
	"testing"

	"gateai_aicp/packages/context-search"

	"go.mongodb.org/mongo-driver/bson"
)

func TestContextV2MongoFileParserVersionMigrationContract(t *testing.T) {
	if contextsearch.FileParserVersion != 6 {
		t.Fatalf("current shared file parser version = %d, want 6", contextsearch.FileParserVersion)
	}
	wantVersions := []int{5, contextsearch.FileParserVersion}

	filters := map[string]bson.M{
		"search": contextV2ActiveFileParsesFilter("namespace-1", []string{"parse-1"}),
		"read": contextV2EvidenceFileParseFilter("namespace-1", contextV2EvidenceLocator{
			SourceType: "task_artifact", SourceID: "artifact-1", ParseID: "parse-1",
		}),
	}
	for name, filter := range filters {
		t.Run(name, func(t *testing.T) {
			versionFilter, ok := filter["parserVersion"].(bson.M)
			if !ok {
				t.Fatalf("parserVersion filter = %#v, want bson.M", filter["parserVersion"])
			}
			gotVersions, ok := versionFilter["$in"].([]int)
			if !ok {
				t.Fatalf("parserVersion.$in = %#v, want []int", versionFilter["$in"])
			}
			if !reflect.DeepEqual(gotVersions, wantVersions) {
				t.Fatalf("parserVersion.$in = %v, want %v", gotVersions, wantVersions)
			}
		})
	}
}
