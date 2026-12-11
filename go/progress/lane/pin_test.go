package lane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// typescriptPin is the commit adamic/language/source.json pins. The adapted tree's build keeps its own
// (go/progress/adapted_tree), and lane keeps this one rather than import that package, since a lane test binary linking
// it would key lane's units on the adapted tree's build code.
func typescriptPin(test testing.TB, repository string) string {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join(repository, "adamic/language/source.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var source struct {
		Commit string `json:"commit"`
	}
	if decodeError := json.Unmarshal(data, &source); decodeError != nil {
		test.Fatal(decodeError)
	}
	return source.Commit
}
