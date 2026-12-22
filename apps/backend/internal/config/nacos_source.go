package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"gopkg.in/yaml.v3"
)

type NacosYAMLBootstrap struct {
	Nacos NacosConfig `json:"Nacos"`
}

type NacosConfig struct {
	IP      string                     `json:"Ip,optional"`
	Port    uint64                     `json:"Port,optional"`
	Configs map[string]NacosConfigItem `json:"Configs,optional"`
}

type NacosConfigItem struct {
	Username            string `json:"Username,optional"`
	Password            string `json:"Password,optional"`
	DataID              string `json:"DataId,optional"`
	NamespaceID         string `json:"NamespaceId,optional"`
	Group               string `json:"Group,optional"`
	TimeoutMs           uint64 `json:"TimeoutMs,default=5000"`
	NotLoadCacheAtStart bool   `json:"NotLoadCacheAtStart,default=true"`
	LogDir              string `json:"LogDir,default=./nacos/log"`
	CacheDir            string `json:"CacheDir,default=./nacos/cache"`
	LogLevel            string `json:"LogLevel,default=info"`
	Format              string `json:"Format,default=yaml"`
}

// NacosEnabled uses the selected file's default when the operator does not
// select an override. Full configuration files default to local operation.
func NacosEnabled(bootstrapFile bool) (bool, error) {
	switch flag := strings.ToLower(strings.TrimSpace(os.Getenv("NACOS_ENABLED"))); flag {
	case "":
		return bootstrapFile, nil
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, errors.New("NACOS_ENABLED must be true or false")
	}
}

type nacosConfigClient interface {
	GetConfig(vo.ConfigParam) (string, error)
	ListenConfig(vo.ConfigParam) error
	CloseClient()
}

// NacosSource owns a single default configuration document. Startup and
// watched updates use the same decoder and never mutate the live Config.
type NacosSource struct {
	client    nacosConfigClient
	format    string
	mu        sync.RWMutex
	content   string
	done      chan struct{}
	closeOnce sync.Once
}

func OpenNacosConfig(cfg NacosConfig) (*NacosSource, *Config, error) {
	item := cfg.Configs["default"]
	host, dataID := strings.TrimSpace(cfg.IP), strings.TrimSpace(item.DataID)
	if host == "" || cfg.Port == 0 || cfg.Port > 65535 || dataID == "" {
		return nil, nil, errors.New("Nacos.Ip, Nacos.Port and Nacos.Configs.default.DataId are required")
	}
	format := strings.ToLower(strings.TrimSpace(item.Format))
	switch format {
	case "":
		format = "yaml"
	case "yaml", "yml", "json":
	default:
		return nil, nil, errors.New("Nacos.Configs.default.Format must be yaml or json")
	}
	group := strings.TrimSpace(item.Group)
	if group == "" {
		group = "DEFAULT_GROUP"
	}
	if item.TimeoutMs == 0 {
		item.TimeoutMs = 5000
	}
	client, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig: &constant.ClientConfig{
			AppName: "codrive-backend", NamespaceId: strings.TrimSpace(item.NamespaceID),
			Username: item.Username, Password: item.Password, TimeoutMs: item.TimeoutMs,
			NotLoadCacheAtStart: item.NotLoadCacheAtStart, LogDir: item.LogDir,
			CacheDir: item.CacheDir, LogLevel: item.LogLevel, UpdateCacheWhenEmpty: false,
		},
		ServerConfigs: []constant.ServerConfig{{IpAddr: host, Port: cfg.Port}},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize Nacos config client: %w", err)
	}
	return startNacosSource(client, vo.ConfigParam{DataId: dataID, Group: group}, format)
}

func startNacosSource(client nacosConfigClient, param vo.ConfigParam, format string) (*NacosSource, *Config, error) {
	content, err := client.GetConfig(param)
	if err != nil {
		client.CloseClient()
		return nil, nil, fmt.Errorf("fetch initial Nacos configuration: %w", err)
	}
	startup, err := decodeNacosConfig(content, format)
	if err != nil {
		client.CloseClient()
		return nil, nil, err
	}
	source := &NacosSource{client: client, format: format, content: content, done: make(chan struct{})}
	param.OnChange = func(_, _, _, updated string) {
		source.mu.Lock()
		source.content = updated
		source.mu.Unlock()
	}
	if err := client.ListenConfig(param); err != nil {
		source.Close()
		return nil, nil, fmt.Errorf("watch Nacos configuration: %w", err)
	}
	return source, startup, nil
}

func (s *NacosSource) Read() (*Config, error) {
	s.mu.RLock()
	content := s.content
	s.mu.RUnlock()
	return decodeNacosConfig(content, s.format)
}

func (s *NacosSource) Close() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.client.CloseClient()
	})
}

func decodeNacosConfig(content, format string) (*Config, error) {
	if strings.TrimSpace(content) == "" {
		return nil, errors.New("Nacos configuration is empty")
	}
	data := []byte(content)
	if format != "json" {
		var document map[string]any
		if err := yaml.Unmarshal(data, &document); err != nil {
			return nil, fmt.Errorf("decode Nacos YAML: %w", err)
		}
		var err error
		data, err = json.Marshal(document)
		if err != nil {
			return nil, fmt.Errorf("convert Nacos YAML: %w", err)
		}
	}

	// Remote snapshots keep their historical JSON-shaped mapping, including
	// omitted fields and explicit nulls. The local startup loader owns defaults.
	data, err := tolerateInvalidBugResolutionSynonyms(data)
	if err != nil {
		return nil, fmt.Errorf("decode Nacos configuration: %w", err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("decode Nacos configuration: %w", err)
	}

	if err := validateNacosConfig(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Legacy Nacos readers treated a malformed optional alias table as absent.
func tolerateInvalidBugResolutionSynonyms(data []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	removed := false
	for name, value := range fields {
		if strings.EqualFold(name, "BugResolutionSynonyms") {
			var aliases map[string][]string
			if err := json.Unmarshal(value, &aliases); err != nil {
				delete(fields, name)
				removed = true
			}
		}
	}
	if removed {
		return json.Marshal(fields)
	}
	return data, nil
}

func validateNacosConfig(c *Config) error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("Nacos configuration must include a server Name")
	}
	if err := ValidateDatabases(c); err != nil {
		return err
	}
	return c.ValidateRedisAndAuth()
}
