package typescript_go_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// Main owns the cache; this adapter verifies every member of the test bundle.
func bridgeProductGet(key string, build func(string) error) (string, error) {
	directory, getError := build_cache.Get(build_cache.Inputs{Name: "bridge-test-bundle", Flags: []string{key}}, build)
	if getError != nil {
		return directory, getError
	}
	return directory, bridgeProductCheck(directory)
}

func bridgeProductCheck(directory string) error {
	data, readError := os.ReadFile(filepath.Join(directory, "products.json"))
	if readError != nil {
		return readError
	}
	var hashes map[string]string
	if decodeError := json.Unmarshal(data, &hashes); decodeError != nil {
		return decodeError
	}
	if len(hashes) != len(bridgeProductNames) {
		return fmt.Errorf("product count: %d, want %d", len(hashes), len(bridgeProductNames))
	}
	for _, name := range bridgeProductNames {
		data, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil {
			return readError
		}
		if hashes[name] != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return fmt.Errorf("product digest: %s", name)
		}
	}
	return nil
}
