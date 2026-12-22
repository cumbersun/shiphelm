package contextv1

import "strings"

type ObjectType string

const (
	ObjectRequirementAsset   ObjectType = "requirement_asset"
	ObjectTaskArtifact       ObjectType = "task_artifact"
	ObjectActivityAttachment ObjectType = "activity_attachment"
)

var validObjectTypes = map[ObjectType]struct{}{
	ObjectRequirementAsset:   {},
	ObjectTaskArtifact:       {},
	ObjectActivityAttachment: {},
}

func (t ObjectType) Valid() bool {
	_, ok := validObjectTypes[ObjectType(strings.TrimSpace(string(t)))]
	return ok
}

func (t ObjectType) IsFileObject() bool {
	return t.Valid()
}
