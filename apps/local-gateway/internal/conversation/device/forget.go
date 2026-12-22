package device

import (
	"context"
	"errors"
)

// Forget removes only this environment's local proof. It does not revoke the
// backend device. Inspect legacy scope before any mutation to avoid resurrection
// or accidentally removing another environment's proof.
func (k MacKeychain) Forget(ctx context.Context) error {
	account, err := k.account()
	if err != nil {
		return err
	}
	legacy, err := k.loadAccount(ctx, "device")
	accounts := []string{}
	if err == nil {
		if legacy.BackendURL == "" {
			return errors.New("旧凭据缺少环境标记，未删除任何凭据，请先核实旧记录所属环境")
		}
		endpoint, parseErr := bindURL(legacy.BackendURL)
		if parseErr != nil {
			return errors.New("旧凭据环境标记无效，未删除任何凭据")
		}
		expected, _ := bindURL(k.BackendURL)
		if endpoint == expected {
			accounts = append(accounts, "device")
		}
	} else if !errors.Is(err, ErrCredentialsNotFound) {
		return errors.New("无法确认旧凭据所属环境，未删除任何凭据，请检查 Keychain 权限及记录完整性")
	}
	// Delete matching legacy first: if the scoped deletion fails, retry is safe
	// and the still-present scoped credential remains usable.
	accounts = append(accounts, account)
	for _, target := range accounts {
		_, err = k.command(ctx, "delete-generic-password", "-s", keychainService, "-a", target)
		if err != nil && !errors.Is(keychainReadError(err), ErrCredentialsNotFound) {
			return errors.New("凭据清除未完成，可能已清除部分同环境条目；请检查 Keychain 权限后重试，不要立即重新绑定")
		}
	}
	return nil
}
