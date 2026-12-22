package handler

import (
	"reflect"
	"testing"
)

func TestSplitNavigationCSVSupportsRepeatedAndCommaSeparatedValues(t *testing.T) {
	got := splitNavigationCSV([]string{"handling,reopened", " closed ", "HANDLING"})
	want := []string{"handling", "reopened", "closed"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitNavigationCSV() = %#v, want %#v", got, want)
	}
}
