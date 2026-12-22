package productacceptance

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"testing"
)

func TestReviewNotRequiredNeedsExplanation(t *testing.T) {
	if !Result("not_required").Valid() {
		t.Fatal("not_required must be a valid acceptance result")
	}
	for _, reason := range []string{"", "   ", "\n\t"} {
		_, err := NewStore(nil).SaveResult(context.Background(), ResultInput{Result: Result("not_required"), Explanation: reason, ActorID: "actor", IdempotencyKey: "key"}, func(_ *gorm.DB, _ Event) error { return nil })
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("blank explanation must fail validation: %v", err)
		}
	}
}
