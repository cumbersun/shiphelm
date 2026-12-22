package registry_test

import (
	"context"
	"testing"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	"gateai_aicp/apps/data-platform/internal/service/context/registry"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type fakeLoader struct{ objectType contextv1.ObjectType }

func (f fakeLoader) ObjectType() contextv1.ObjectType { return f.objectType }
func (fakeLoader) Load(context.Context, domain.ObjectRef) (domain.FileSourceSnapshot, error) {
	return domain.FileSourceSnapshot{}, nil
}

func TestRegistryRejectsDuplicateObjectType(t *testing.T) {
	items := registry.New()
	loader := fakeLoader{objectType: contextv1.ObjectTaskArtifact}
	if err := items.Register(loader); err != nil {
		t.Fatal(err)
	}
	if err := items.Register(loader); err == nil {
		t.Fatal("duplicate Register() error = nil")
	}
}
