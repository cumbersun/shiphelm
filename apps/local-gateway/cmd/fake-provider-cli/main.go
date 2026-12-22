/**
 * @file apps/local-gateway/cmd/fake-provider-cli/main.go
 * @module local-conversation/testkit
 * @description 暴露可作为子进程启动的 Fake Provider CLI，供 Adapter、Supervisor 与端到端测试复用。
 * @owner Snow-Web3-BE
 */
package main

import (
	"fmt"
	"os"

	"gateai_aicp/apps/local-gateway/internal/conversation/testkit/fakecli"
)

func main() {
	if err := fakecli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
