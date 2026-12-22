// Package envconfig loads optional local configuration without logging credentials.
package envconfig

import (
	"fmt"
	"github.com/joho/godotenv"
	"os"
)

// LoadOptional validates every existing file before applying values. Process
// variables win; among files, the first occurrence wins (godotenv.Load semantics).
// A missing file is optional; unreadable or malformed files stop startup.
func LoadOptional(paths ...string) error {
	values := make(map[string]string)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("cannot read env file %q; check file permissions", path)
		}
		parsed, err := godotenv.Unmarshal(string(raw))
		if err != nil {
			return fmt.Errorf("invalid env file %q; check KEY=value syntax, comments and quotes (values omitted)", path)
		}
		for key, value := range parsed {
			if _, exists := values[key]; !exists {
				values[key] = value
			}
		}
	}
	for key, value := range values {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("cannot apply env configuration; check variable names and values (values omitted)")
		}
	}
	return nil
}
