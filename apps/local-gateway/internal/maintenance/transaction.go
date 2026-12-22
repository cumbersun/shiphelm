// Package maintenance owns local process maintenance, never platform task state.
package maintenance

import "fmt"

type Transaction struct {
	Download, Wait, Backup, Stop, Replace, Start, Verify, Restore func() error
}

func RunTransaction(op Transaction) error {
	for _, step := range []func() error{op.Download, op.Wait, op.Backup, op.Stop} {
		if err := step(); err != nil {
			return err
		}
	}
	for _, step := range []func() error{op.Replace, op.Start, op.Verify} {
		if err := step(); err != nil {
			if restoreErr := op.Restore(); restoreErr != nil {
				return fmt.Errorf("更新失败：%v；恢复未完成：%w", err, restoreErr)
			}
			return fmt.Errorf("更新失败，已恢复原版本：%w", err)
		}
	}
	return nil
}
