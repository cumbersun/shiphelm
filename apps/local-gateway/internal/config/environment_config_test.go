package config

import (
	"github.com/zeromicro/go-zero/core/conf"
	"testing"
)

func TestEnvironmentConfigLoadsInstalledJSON(t *testing.T) {
	var c Config
	data := []byte(`{"BackendURL":"https://backend.example.com","Environments":[{"id":"production","name":"Production","backend_url":"https://backend.example.com","origins":["https://app.example.com"]}]}`)
	if err := conf.LoadFromJsonBytes(data, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Environments) != 1 || c.Environments[0].BackendURL != "https://backend.example.com" {
		t.Fatalf("%+v", c.Environments)
	}
}
