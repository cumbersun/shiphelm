package logic

import (
	"reflect"
	"testing"
)

func TestValidateRequirementCollaborationBusinessIDs(t *testing.T) {
	t.Run("returns error when collaboration contains lead", func(t *testing.T) {
		err := validateRequirementCollaborationBusinessIDs([]string{"biz-a", "biz-b"}, "biz-b")
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
	})

	t.Run("allows empty lead business id", func(t *testing.T) {
		err := validateRequirementCollaborationBusinessIDs([]string{"biz-a", "biz-b"}, "")
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
	})

	t.Run("allows collaboration without lead", func(t *testing.T) {
		err := validateRequirementCollaborationBusinessIDs([]string{"biz-a", "biz-c"}, "biz-b")
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
	})
}

func TestMergeRequirementBusinessLinePatchLinks(t *testing.T) {
	tests := []struct {
		name                 string
		existing             []string
		oldBusinessID        string
		oldLeadBusinessID    string
		newBusinessID        string
		newLeadBusinessID    string
		patchedCollaboration *[]string
		want                 []string
	}{
		{
			name:              "initiating patch does not refill new launch business",
			existing:          []string{"launch-old", "lead", "collaboration-a", "collaboration-b"},
			oldBusinessID:     "launch-old",
			oldLeadBusinessID: "lead",
			newBusinessID:     "launch-new",
			newLeadBusinessID: "lead",
			want:              []string{"launch-old", "collaboration-a", "collaboration-b"},
		},
		{
			name:              "lead patch keeps non-lead existing links",
			existing:          []string{"launch", "lead-old", "collaboration-a", "collaboration-b"},
			oldBusinessID:     "launch",
			oldLeadBusinessID: "lead-old",
			newBusinessID:     "launch",
			newLeadBusinessID: "lead-new",
			want:              []string{"launch", "collaboration-a", "collaboration-b"},
		},
		{
			name:                 "collaboration patch overwrites with patched collaboration only",
			existing:             []string{"launch", "lead", "collaboration-old"},
			oldBusinessID:        "launch",
			oldLeadBusinessID:    "lead",
			newBusinessID:        "launch",
			newLeadBusinessID:    "lead",
			patchedCollaboration: stringSlicePointer([]string{"collaboration-new"}),
			want:                 []string{"collaboration-new"},
		},
		{
			name:                 "collaboration patch does not add identity links to collaboration-only storage",
			existing:             []string{"collaboration-old"},
			oldBusinessID:        "launch",
			oldLeadBusinessID:    "lead",
			newBusinessID:        "launch",
			newLeadBusinessID:    "lead",
			patchedCollaboration: stringSlicePointer([]string{"collaboration-new"}),
			want:                 []string{"collaboration-new"},
		},
		{
			name:              "initiating patch leaves collaboration-only storage intact",
			existing:          []string{"collaboration-a", "collaboration-b"},
			oldBusinessID:     "launch-old",
			oldLeadBusinessID: "lead",
			newBusinessID:     "launch-new",
			newLeadBusinessID: "lead",
			want:              []string{"collaboration-a", "collaboration-b"},
		},
		{
			name:              "lead patch leaves collaboration-only storage intact",
			existing:          []string{"collaboration-a", "collaboration-b"},
			oldBusinessID:     "launch",
			oldLeadBusinessID: "lead-old",
			newBusinessID:     "launch",
			newLeadBusinessID: "lead-new",
			want:              []string{"collaboration-a", "collaboration-b"},
		},
		{
			name:                 "collaboration patch excludes lead but keeps non-lead ids",
			existing:             []string{"launch", "lead", "collaboration-old"},
			oldBusinessID:        "launch",
			oldLeadBusinessID:    "lead",
			newBusinessID:        "launch",
			newLeadBusinessID:    "lead",
			patchedCollaboration: stringSlicePointer([]string{"launch", "lead", "collaboration-new", "collaboration-new"}),
			want:                 []string{"launch", "collaboration-new"},
		},
		{
			name:                 "clearing collaboration clears aggregate links too",
			existing:             []string{"launch", "lead", "collaboration-old"},
			oldBusinessID:        "launch",
			oldLeadBusinessID:    "lead",
			newBusinessID:        "launch",
			newLeadBusinessID:    "lead",
			patchedCollaboration: stringSlicePointer([]string{}),
			want:                 []string{},
		},
		{
			name:                 "clearing collaboration empties collaboration-only storage",
			existing:             []string{"collaboration-old"},
			oldBusinessID:        "launch",
			oldLeadBusinessID:    "lead",
			newBusinessID:        "launch",
			newLeadBusinessID:    "lead",
			patchedCollaboration: stringSlicePointer([]string{}),
			want:                 []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mergeRequirementBusinessLinePatchLinks(
				tt.existing,
				tt.oldBusinessID,
				tt.oldLeadBusinessID,
				tt.newBusinessID,
				tt.newLeadBusinessID,
				tt.patchedCollaboration,
			)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("merged business IDs = %v, want %v", got, tt.want)
			}
		})
	}
}

func stringSlicePointer(value []string) *[]string {
	return &value
}
