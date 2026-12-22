/**
 * @file packages/local-conversation-contract/protocol/fixtures.go
 * @module local-conversation-contract/protocol
 * @description 导出协议 Golden fixture，供 Backend、Gateway 和测试替身共同解码验证。
 * @owner Snow-Web3-BE
 */
package protocol

import (
	"embed"
	"fmt"
)

//go:embed testdata/*.json
var fixtureFS embed.FS

func Fixture(name string) ([]byte, error) {
	data, err := fixtureFS.ReadFile("testdata/" + name + ".json")
	if err != nil {
		return nil, fmt.Errorf("read protocol fixture %q: %w", name, err)
	}
	return data, nil
}
