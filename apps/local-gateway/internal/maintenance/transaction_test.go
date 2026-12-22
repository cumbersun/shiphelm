package maintenance

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTransaction(t *testing.T) {
	for _, tc := range []struct {
		name, failure string
		want          []string
	}{
		{"success", "", []string{"download", "wait", "backup", "stop", "replace", "start", "verify"}},
		{"download fails without stopping", "download", []string{"download"}},
		{"busy or cancelled leaves old alive", "wait", []string{"download", "wait"}},
		{"backup failure leaves old untouched", "backup", []string{"download", "wait", "backup"}},
		{"startup failure restores", "start", []string{"download", "wait", "backup", "stop", "replace", "start", "restore"}},
		{"stop refused leaves old untouched", "stop", []string{"download", "wait", "backup", "stop"}},
		{"verify fails restores and verifies old", "verify", []string{"download", "wait", "backup", "stop", "replace", "start", "verify", "restore"}},
		{"replace failure restores", "replace", []string{"download", "wait", "backup", "stop", "replace", "restore"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			f := func(name string) func() error {
				return func() error {
					calls = append(calls, name)
					if tc.failure == name {
						return errors.New(name)
					}
					return nil
				}
			}
			err := RunTransaction(Transaction{Download: f("download"), Wait: f("wait"), Backup: f("backup"), Stop: f("stop"), Replace: f("replace"), Start: f("start"), Verify: f("verify"), Restore: f("restore")})
			if (err != nil) != (tc.failure != "") {
				t.Fatalf("error %v", err)
			}
			if !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("got %v want %v", calls, tc.want)
			}
		})
	}
}

func TestFailedRecoveryNeverReportsRestored(t *testing.T) {
	ok := func() error { return nil }
	err := RunTransaction(Transaction{Download: ok, Wait: ok, Backup: ok, Stop: ok, Replace: ok, Start: func() error { return errors.New("start") }, Verify: ok, Restore: func() error { return errors.New("restore") }})
	if err == nil || !strings.Contains(err.Error(), "恢复未完成") || strings.Contains(err.Error(), "已恢复") {
		t.Fatal(err)
	}
}
