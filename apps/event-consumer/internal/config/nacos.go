package config

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"gopkg.in/yaml.v3"
)

type NacosBootstrap struct {
	IP      string                     `yaml:"Ip"`
	Port    uint64                     `yaml:"Port"`
	Configs map[string]NacosConfigItem `yaml:"Configs"`
}

type NacosConfigItem struct {
	NamespaceID         string `yaml:"NamespaceId"`
	Username            string `yaml:"Username"`
	Password            string `yaml:"Password"`
	DataID              string `yaml:"DataId"`
	Group               string `yaml:"Group"`
	TimeoutMs           uint64 `yaml:"TimeoutMs"`
	NotLoadCacheAtStart bool   `yaml:"NotLoadCacheAtStart"`
	LogDir              string `yaml:"LogDir"`
	CacheDir            string `yaml:"CacheDir"`
	LogLevel            string `yaml:"LogLevel"`
	Format              string `yaml:"Format"`
}

type nacosBootstrapFile struct {
	Nacos *NacosBootstrap `yaml:"Nacos"`
}

var loadRemoteConfig = loadFromNacos

func decodeNacosBootstrap(data []byte) (*NacosBootstrap, error) {
	var file nacosBootstrapFile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&file); err != nil {
		return nil, err
	}
	if file.Nacos == nil {
		return nil, nil
	}
	if strings.TrimSpace(file.Nacos.IP) == "" || file.Nacos.Port == 0 {
		return nil, fmt.Errorf("Nacos.Ip and Nacos.Port are required")
	}
	if len(file.Nacos.Configs) == 0 {
		return nil, fmt.Errorf("Nacos.Configs must contain at least one config item")
	}
	return file.Nacos, nil
}

func isNacosEnabled() bool {
	raw, ok := os.LookupEnv("NACOS_ENABLED")
	if !ok || strings.TrimSpace(raw) == "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func loadFromNacos(bootstrap NacosBootstrap) (Config, error) {
	item, ok := bootstrap.Configs[defaultDatabaseKey]
	if !ok {
		return Config{}, fmt.Errorf("Nacos.Configs.default is required")
	}
	for key, config := range bootstrap.Configs {
		if strings.TrimSpace(config.DataID) == "" {
			return Config{}, fmt.Errorf("Nacos.Configs.%s.DataId is required", key)
		}
	}
	if strings.TrimSpace(item.Group) == "" {
		item.Group = "DEFAULT_GROUP"
	}
	if item.TimeoutMs == 0 {
		item.TimeoutMs = 5000
	}
	switch strings.ToLower(strings.TrimSpace(item.Format)) {
	case "", "yaml", "yml", "json":
	default:
		return Config{}, fmt.Errorf("Nacos.Configs.default.Format must be yaml or json")
	}

	client, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig: &constant.ClientConfig{
			NamespaceId:         item.NamespaceID,
			Username:            item.Username,
			Password:            item.Password,
			TimeoutMs:           item.TimeoutMs,
			NotLoadCacheAtStart: item.NotLoadCacheAtStart,
			LogDir:              item.LogDir,
			CacheDir:            item.CacheDir,
			LogLevel:            item.LogLevel,
		},
		ServerConfigs: []constant.ServerConfig{{IpAddr: bootstrap.IP, Port: bootstrap.Port}},
	})
	if err != nil {
		return Config{}, fmt.Errorf("create Nacos config client: %w", err)
	}
	defer client.CloseClient()

	content, err := client.GetConfig(vo.ConfigParam{DataId: item.DataID, Group: item.Group})
	if err != nil {
		return Config{}, fmt.Errorf("fetch Nacos DataId %q in group %q: %w", item.DataID, item.Group, err)
	}
	return decodeNacosConfig(content)
}

func decodeNacosConfig(content string) (Config, error) {
	var cfg Config
	if strings.TrimSpace(content) == "" {
		return cfg, fmt.Errorf("Nacos returned an empty configuration")
	}
	if err := yaml.Unmarshal([]byte(content), &cfg); err != nil {
		return Config{}, fmt.Errorf("decode Nacos configuration: %w", err)
	}
	return cfg, nil
}
