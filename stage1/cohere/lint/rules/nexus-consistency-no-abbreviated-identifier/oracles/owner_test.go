package oracles

import (
	"os"
	"path/filepath"
	"testing"
)

// Not parallel: changes the working directory and enables production before tests run.
func TestMain(suite *testing.M) {
	if chdirError := os.Chdir(".."); chdirError != nil {
		panic(chdirError)
	}
	producer = true
	os.Exit(suite.Run())
}

func TestProduct_TypedOwnership(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	oracle := TypedOwnership(test, root)
	info, statError := os.Stat(oracle)
	if statError != nil {
		test.Fatal(statError)
	}
	if info.Mode()&0o111 == 0 {
		test.Fatal("typed oracle is not executable")
	}
}
