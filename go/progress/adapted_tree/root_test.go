package adapted_tree

import (
	"os"
	"path/filepath"
	"testing"
)

// The build takes its checkout from adamic/language/api's install as Product hands it, never from the directory its
// caller's tests run in, so a lane at any depth builds the same tree. An install named anywhere else, or by a relative
// path, is refused rather than read as some other checkout. Mutants: the suffix check dropped (the typescript install
// reads as a checkout), and the absolute check dropped (a relative install reads as one), each red.
func TestTheAdaptedTreeBuildFindsItsCheckoutFromTheApiInstall(test *testing.T) {
	test.Parallel()
	checkout := filepath.Join(string(filepath.Separator), "boxes", "checkout")
	found, repositoryOfError := repositoryOf(filepath.Join(checkout, "adamic/language", "api", "node_modules"))
	if repositoryOfError != nil || found != checkout {
		test.Fatalf(
			"adamic/language/api's install in %s gave the checkout %q (%v), want %s",
			checkout,
			found,
			repositoryOfError,
			checkout,
		)
	}
	for _, refused := range []string{
		filepath.Join(checkout, "adamic/language", "typescript", "node_modules"),
		filepath.Join("checkout", "adamic/language", "api", "node_modules"),
		filepath.Join(checkout, "node_modules"),
	} {
		if found, repositoryOfError := repositoryOf(refused); repositoryOfError == nil {
			test.Fatalf(
				"%s was read as adamic/language/api's install, in the checkout %s, want it refused",
				refused,
				found,
			)
		}
	}
}

// The checkout found from this package's directory is one above it that holds apply.py, the file the build reads as a
// file of the checkout, at whatever depth the package sits.
func TestTheAdaptedTreeCheckoutHoldsApply(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	directory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		test.Fatal(workingDirectoryError)
	}
	if relative, relativeError := filepath.Rel(root, directory); relativeError != nil || !filepath.IsLocal(relative) {
		test.Fatalf("the checkout %s found from %s isn't above it (%v)", root, directory, relativeError)
	}
	if _, statError := os.Stat(filepath.Join(root, "adamic/language", "apply.py")); statError != nil {
		test.Fatalf("the checkout %s holds no adamic/language/apply.py: %v", root, statError)
	}
}
