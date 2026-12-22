package providersetup

import "context"

type Installer struct{ Run CommandRunner }

// Commands are fixed application code. The browser supplies only a Provider,
// never a URL or shell fragment. Installation policy belongs to the vendor.
func officialInstallCommand(provider string) (string, bool) {
	switch provider {
	case "cursor":
		return "curl https://cursor.com/install -fsS | bash", true
	case "claude":
		return "curl -fsSL https://claude.ai/install.sh | bash", true
	case "codex":
		return "curl -fsSL https://chatgpt.com/codex/install.sh | sh", true
	}
	return "", false
}

func SupportsInstallation(provider, platform, arch string) bool {
	_, known := officialInstallCommand(provider)
	return known && platform == "darwin" && (arch == "arm64" || arch == "amd64")
}

func (i *Installer) Install(ctx context.Context, provider string, progress Progress) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	command, ok := officialInstallCommand(provider)
	if !ok {
		return setupError("unsupported_provider")
	}
	run := i.Run
	if run == nil {
		run = runNativeCommand
	}
	progress("installing", nil)
	// pipefail preserves curl's failure when an empty bash/sh would exit 0.
	exit, err := run(ctx, NativeCommand{Binary: "/bin/bash", Args: []string{"-o", "pipefail", "-c", command}, Env: []string{"NO_COLOR=1"}})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || exit != 0 {
		return setupError("install_failed")
	}
	return nil
}
