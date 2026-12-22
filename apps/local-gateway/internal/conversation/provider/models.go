/**
 * @file apps/local-gateway/internal/conversation/provider/models.go
 * @module local-gateway/conversation/provider
 * @description Codex/Cursor 动态模型目录解析与 15 秒只读探测；Claude 明确不声明静态权威目录。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/pelletier/go-toml/v2"
)

func ProbeModels(ctx context.Context, name Name) (ModelCatalog, error) {
	if name == Claude {
		return ModelCatalog{Models: []protocol.Model{}, Source: "unavailable"}, nil
	}
	path, err := resolveProviderExecutable(ctx, name)
	if err != nil {
		return ModelCatalog{Models: []protocol.Model{}, Source: "unavailable"}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{"--list-models"}
	if name == Codex {
		args = []string{"debug", "models", "--bundled"}
	}
	out, err := exec.CommandContext(probeCtx, path, args...).Output()
	if err != nil {
		return ModelCatalog{Models: []protocol.Model{}, Source: "unavailable"}, err
	}
	var models []protocol.Model
	if name == Cursor {
		models = parseCursorModels(out)
	} else {
		models, err = parseCodexModels(out)
		if err == nil {
			source := os.Getenv("CODEX_HOME")
			if source == "" {
				if home, e := os.UserHomeDir(); e == nil {
					source = filepath.Join(home, ".codex")
				}
			}
			models = codexConfiguredModels(source, models)
		}
	}
	if err != nil || len(models) == 0 {
		if err == nil {
			err = errors.New("provider returned an empty model catalog")
		}
		return ModelCatalog{Models: []protocol.Model{}, Source: "unavailable"}, err
	}
	return ModelCatalog{Models: models, Source: "provider"}, nil
}

// Match the personal configuration copied into the execution home. Never expose
// configuration contents or guess the default from model catalog ordering.
func codexConfiguredModels(source string, models []protocol.Model) []protocol.Model {
	data, err := os.ReadFile(filepath.Join(source, "config.toml"))
	if os.IsNotExist(err) {
		return models
	}
	config := map[string]any{}
	if err != nil || toml.Unmarshal(data, &config) != nil {
		for i := range models {
			models[i].IsDefault = false
		}
		return models
	}
	model, _ := config["model"].(string)
	if profile, ok := config["profile"].(string); ok {
		if profiles, ok := config["profiles"].(map[string]any); ok {
			if active, ok := profiles[profile].(map[string]any); ok {
				if selected, ok := active["model"].(string); ok && strings.TrimSpace(selected) != "" {
					model = selected
				}
			}
		}
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return models
	}
	found := false
	for i := range models {
		models[i].IsDefault = models[i].ID == model
		found = found || models[i].IsDefault
	}
	if !found {
		models = append(models, protocol.Model{ID: model, Label: model, IsDefault: true})
	}
	return models
}

func parseCursorModels(data []byte) []protocol.Model {
	lines := bytes.Split(data, []byte{'\n'})
	models := make([]protocol.Model, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(strings.TrimSpace(string(line)), " - ", 2)
		if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
			continue
		}
		label := strings.TrimSpace(parts[0])
		if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
			label = strings.TrimSpace(parts[1])
		}
		models = append(models, protocol.Model{ID: strings.TrimSpace(parts[0]), Label: label})
	}
	return models
}

func parseCodexModels(data []byte) ([]protocol.Model, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	var models []protocol.Model
	var visit func(any)
	visit = func(value any) {
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				visit(item)
			}
		case map[string]any:
			slug, _ := typed["slug"].(string)
			visibility, _ := typed["visibility"].(string)
			if slug != "" && visibility != "hide" {
				label, _ := typed["display_name"].(string)
				if label == "" {
					label = slug
				}
				isDefault, _ := typed["is_default"].(bool)
				models = append(models, protocol.Model{ID: slug, Label: label, IsDefault: isDefault})
			}
			for key, child := range typed {
				if key != "slug" && key != "visibility" && key != "display_name" {
					visit(child)
				}
			}
		}
	}
	visit(root)
	return models, nil
}
