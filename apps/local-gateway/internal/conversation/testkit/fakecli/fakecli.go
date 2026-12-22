/**
 * @file apps/local-gateway/internal/conversation/testkit/fakecli/fakecli.go
 * @module local-conversation/testkit
 * @description 为 Codex、Cursor、Claude Adapter 测试提供确定性协议输出，支持成功、恢复拒绝和非法 JSON 场景。
 * @owner Snow-Web3-BE
 */
package fakecli

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// Run executes the fake provider protocol against injected streams.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if os.Getenv("FAKE_PROVIDER_DESCENDANT") == "1" {
		for {
			time.Sleep(time.Second)
		}
	}
	flags := flag.NewFlagSet("fake-provider-cli", flag.ContinueOnError)
	flags.SetOutput(stderr)
	provider := flags.String("provider", "", "codex, cursor, or claude")
	scenario := flags.String("scenario", "success", "success, resume-rejected, invalid-json, hang, or hang-child")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *provider != "codex" && *provider != "cursor" && *provider != "claude" {
		return fmt.Errorf("unsupported fake provider %q", *provider)
	}
	if *scenario == "invalid-json" {
		_, err := io.WriteString(stdout, "{invalid\n")
		return err
	}
	if *scenario == "resume-rejected" {
		return writeEvent(stdout, map[string]any{"fixture_kind": "resume_rejected", "provider": *provider, "message": "session not found"})
	}
	if *scenario == "hang" {
		_, _ = io.Copy(io.Discard, stdin)
		for {
			time.Sleep(time.Second)
		}
	}
	if *scenario == "hang-child" {
		child := exec.Command(os.Args[0], os.Args[1:]...)
		child.Env = append(os.Environ(), "FAKE_PROVIDER_DESCENDANT=1")
		child.Stdout, child.Stderr = io.Discard, io.Discard
		if err := child.Start(); err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, stdin)
		for {
			time.Sleep(time.Second)
		}
	}
	if *scenario != "success" {
		return fmt.Errorf("unsupported fake scenario %q", *scenario)
	}

	scanner := bufio.NewScanner(stdin)
	prompt := ""
	if scanner.Scan() {
		prompt = scanner.Text()
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	events := []map[string]any{
		{"fixture_kind": "session", "provider": *provider, "session_id": *provider + "-session-1"},
		{"fixture_kind": "text", "provider": *provider, "content": prompt},
		{"fixture_kind": "usage", "provider": *provider, "input_tokens": 1, "output_tokens": 1},
		{"fixture_kind": "completed", "provider": *provider, "final_text": prompt},
	}
	for _, event := range events {
		if err := writeEvent(stdout, event); err != nil {
			return err
		}
	}
	return nil
}

func writeEvent(out io.Writer, event map[string]any) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("empty fake event")
	}
	_, err = fmt.Fprintf(out, "%s\n", data)
	return err
}
