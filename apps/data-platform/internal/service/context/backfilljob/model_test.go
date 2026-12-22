package backfilljob_test

import (
	"testing"

	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"
)

func TestNormalizeOptionsDefaultsToSafeDryRun(t *testing.T) {
	options, err := backfilljob.NormalizeOptions(backfilljob.TypeS3History, backfilljob.OptionsInput{})
	if err != nil {
		t.Fatal(err)
	}
	if !options.DryRun || options.Source != "all" || options.BatchSize != 100 || options.Concurrency != 2 || options.RatePerSecond != 2 {
		t.Fatalf("options = %+v", options)
	}
}

func TestNormalizeMongoOptions(t *testing.T) {
	live := false
	options, err := backfilljob.NormalizeOptions(backfilljob.TypeMongoContextSearch, backfilljob.OptionsInput{DryRun: &live})
	if err != nil {
		t.Fatal(err)
	}
	if options.DryRun || options.Collection != "all" || options.BatchSize != 200 || !options.EnsureIndexes {
		t.Fatalf("options = %+v", options)
	}
}
