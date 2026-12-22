package maintenance

import "fmt"

// Binding is committed to the target platform before local configuration changes.
// Restore only restores local configuration/runtime, never undoes a remote binding.
type EnvironmentSwitch struct {
	Prepare, Bind, Stop, Configure, Start, Verify, Restore func() error
}

func SwitchEnvironment(op EnvironmentSwitch) error {
	for _, step := range []func() error{op.Prepare, op.Bind} {
		if err := step(); err != nil {
			return err
		}
	}
	for _, step := range []func() error{op.Stop, op.Configure, op.Start, op.Verify} {
		if err := step(); err != nil {
			if recovery := op.Restore(); recovery != nil {
				return fmt.Errorf("连接未完成：%v；原环境恢复失败：%w；目标环境已保存的绑定保留", err, recovery)
			}
			return fmt.Errorf("连接未完成，已恢复原环境；目标环境已保存的绑定保留：%w", err)
		}
	}
	return nil
}
