package maintenance

import (
	"errors"
	"reflect"
	"testing"
)

func TestEnvironmentSwitchOrderAndRecovery(t *testing.T) {
	for _, failure := range []string{"", "prepare", "bind", "stop", "configure", "start", "verify"} {
		t.Run(failure, func(t *testing.T) {
			var calls []string
			step := func(name string) func() error {
				return func() error {
					calls = append(calls, name)
					if name == failure {
						return errors.New(name)
					}
					return nil
				}
			}
			err := SwitchEnvironment(EnvironmentSwitch{Prepare: step("prepare"), Bind: step("bind"), Stop: step("stop"), Configure: step("configure"), Start: step("start"), Verify: step("verify"), Restore: step("restore")})
			expected := []string{"prepare", "bind", "stop", "configure", "start", "verify"}
			if failure != "" {
				for i, name := range expected {
					if name == failure {
						expected = expected[:i+1]
						break
					}
				}
				if failure != "prepare" && failure != "bind" {
					expected = append(expected, "restore")
				}
			}
			if !reflect.DeepEqual(calls, expected) || (err != nil) != (failure != "") {
				t.Fatalf("calls %v err %v", calls, err)
			}
		})
	}
}
