package config

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"gopkg.in/yaml.v3"
)

const defaultNacosConfigKey = "default"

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
}

type nacosBootstrapFile struct {
	Nacos *NacosBootstrap `yaml:"Nacos"`
}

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
	item, ok := file.Nacos.Configs[defaultNacosConfigKey]
	if !ok {
		return nil, fmt.Errorf("Nacos.Configs.%s is required", defaultNacosConfigKey)
	}
	if strings.TrimSpace(item.DataID) == "" {
		return nil, fmt.Errorf("Nacos.Configs.%s.DataId is required", defaultNacosConfigKey)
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

func fetchRemoteConfig(bootstrap NacosBootstrap) ([]byte, error) {
	item := bootstrap.Configs[defaultNacosConfigKey]
	if strings.TrimSpace(item.Group) == "" {
		item.Group = "DEFAULT_GROUP"
	}
	if item.TimeoutMs == 0 {
		item.TimeoutMs = 10_000
	}
	if strings.TrimSpace(item.LogDir) == "" {
		item.LogDir = "/tmp/data-platform-nacos/log"
	}
	if strings.TrimSpace(item.CacheDir) == "" {
		item.CacheDir = "/tmp/data-platform-nacos/cache"
	}
	if strings.TrimSpace(item.LogLevel) == "" {
		item.LogLevel = "info"
	}
	log.Printf("loading configuration from Nacos: server=%s:%d namespace=%q data_id=%q group=%q",
		strings.TrimSpace(bootstrap.IP), bootstrap.Port, strings.TrimSpace(item.NamespaceID),
		strings.TrimSpace(item.DataID), strings.TrimSpace(item.Group))

	client, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig: &constant.ClientConfig{
			TimeoutMs:            item.TimeoutMs,
			NamespaceId:          strings.TrimSpace(item.NamespaceID),
			AppName:              "codrive-data-platform",
			Username:             strings.TrimSpace(item.Username),
			Password:             item.Password,
			NotLoadCacheAtStart:  item.NotLoadCacheAtStart,
			CacheDir:             item.CacheDir,
			LogDir:               item.LogDir,
			LogLevel:             item.LogLevel,
			UpdateCacheWhenEmpty: false,
		},
		ServerConfigs: []constant.ServerConfig{{
			IpAddr: strings.TrimSpace(bootstrap.IP),
			Port:   bootstrap.Port,
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("create client: %w", err)
	}
	defer client.CloseClient()

	content, err := client.GetConfig(vo.ConfigParam{
		DataId: strings.TrimSpace(item.DataID),
		Group:  strings.TrimSpace(item.Group),
	})
	if err != nil {
		return nil, fmt.Errorf("fetch DataId %q group %q: %w", item.DataID, item.Group, err)
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("DataId %q group %q returned empty content", item.DataID, item.Group)
	}
	log.Printf("configuration loaded from Nacos: namespace=%q data_id=%q group=%q bytes=%d",
		strings.TrimSpace(item.NamespaceID), strings.TrimSpace(item.DataID), strings.TrimSpace(item.Group), len(content))
	return []byte(os.ExpandEnv(content)), nil
}
