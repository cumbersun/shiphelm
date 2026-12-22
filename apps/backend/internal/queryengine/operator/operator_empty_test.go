package operator

import "testing"

func TestBuildEmptyCheck_TextTreatsBlank(t *testing.T) {
	got, args, err := BuildEmptyCheck("r.title", OpIsEmpty, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "(r.title IS NULL OR r.title = '')" {
		t.Fatalf("got %q", got)
	}
	if len(args) != 0 {
		t.Fatalf("args = %#v", args)
	}

	got, _, err = BuildEmptyCheck("r.title", OpIsNotEmpty, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "(r.title IS NOT NULL AND r.title <> '')" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildEmptyCheck_TemporalOnlyNull(t *testing.T) {
	got, _, err := BuildEmptyCheck("r.released_at", OpIsEmpty, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "r.released_at IS NULL" {
		t.Fatalf("got %q", got)
	}

	got, _, err = BuildEmptyCheck("r.released_at", OpIsNotEmpty, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "r.released_at IS NOT NULL" {
		t.Fatalf("got %q", got)
	}
}

func TestBuildEmptyCheck_RejectsValue(t *testing.T) {
	if _, _, err := BuildEmptyCheck("r.released_at", OpIsEmpty, "", false); err == nil {
		t.Fatal("expected error")
	}
}
