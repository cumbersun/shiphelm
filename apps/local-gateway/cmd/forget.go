package cmd

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"github.com/spf13/cobra"
)

var forgetPortOccupied = portOccupied

func init() {
	serviceCmd.AddCommand(newForgetCommand(func(ctx context.Context, backend string) error {
		return (device.MacKeychain{BackendURL: backend}).Forget(ctx)
	}))
}

func newForgetCommand(forget func(context.Context, string) error) *cobra.Command {
	var backend string
	cmd := &cobra.Command{Use: "forget", Short: "按环境清除本机绑定凭据（不撤销后端绑定）", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&backend, "backend-url", "", "要清除凭据的 Backend URL（必填，不从配置推断）")
	_ = cmd.MarkFlagRequired("backend-url")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		backend = strings.TrimSpace(backend)
		u, err := url.Parse(backend)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("请提供有效的 http/https Backend URL，不能包含账号密码")
		}
		// Match the credential-store environment key: path/query are not identity.
		u.Path, u.RawPath, u.RawQuery, u.Fragment = "", "", "", ""
		backend = u.String()
		notice(cmd.OutOrStdout(), "提示", "即将清除目标环境的本机绑定凭据")
		detail(cmd.OutOrStdout(), "目标环境", backend)
		detail(cmd.OutOrStdout(), "保留内容", "平台记录、本机配置和会话")
		detail(cmd.OutOrStdout(), "影响", "删除不可撤销；重新绑定可能生成新 Gateway ID，影响旧会话续用")
		fmt.Fprint(cmd.OutOrStdout(), "输入 yes 确认：")
		answer, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if err != nil || strings.TrimSpace(answer) != "yes" {
			notice(cmd.OutOrStdout(), "提示", "已取消，未删除凭据。")
			return nil
		}
		unlock, err := lifecycle.Lock(managementDir(), "operation.lock")
		if err != nil {
			return fmt.Errorf("其他 Gateway 管理操作正在进行，未删除凭据: %w", err)
		}
		defer unlock()
		// Hold the same lock as server throughout deletion, preventing a server
		// from starting and loading a credential during the check/delete window.
		unlockInstance, err := lifecycle.Lock(managementDir(), "instance.lock")
		if err != nil {
			return fmt.Errorf("Gateway 仍在运行或状态无法确认，请先停止服务再清除凭据: %w", err)
		}
		defer unlockInstance()
		if forgetPortOccupied(18082) {
			return fmt.Errorf("18082 仍有服务监听，请先停止旧 Gateway；未删除凭据")
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
		defer cancel()
		if err := forget(ctx, backend); err != nil {
			return err
		}
		notice(cmd.OutOrStdout(), "完成", "已清除目标环境的本机绑定凭据（不存在的凭据无需处理）")
		detail(cmd.OutOrStdout(), "目标环境", backend)
		detail(cmd.OutOrStdout(), "说明", "本机服务未启动，平台绑定记录仍保留")
		return nil
	}
	return cmd
}
