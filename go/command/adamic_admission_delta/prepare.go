package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Tools come from go/setup/setup.sh's environment. Checkout-local declarations
// must instead be this checkout's own pinned install: the one already laid in
// the invoking repository root when it digests to this checkout's pin, else
// npm's install from this checkout's own package lock (#zvaxp1x).
func prepareCheckout(root, tree string) error {
	return provisionCheckout(root, tree, toolchain.Path, copyInstall)
}

// provisionCheckout is prepareCheckout with the tool lookup and the copy given, so a test can take npm away on a box
// that has one, and lose an entry in the copy.
func provisionCheckout(
	root, tree string,
	tool func(name string) (string, error),
	copyTree func(source, target string) error,
) error {
	api := filepath.Join(tree, filepath.FromSlash(revisionPath(tree, "adamic/language/api")))
	if _, statError := os.Stat(filepath.Join(api, "package-lock.json")); os.IsNotExist(statError) {
		return nil
	} else if statError != nil {
		return statError
	}
	laid := filepath.Join(root, "adamic/language", "api", "node_modules")
	pin, unused, laidInstallError := laidInstall(root, api, tool)
	if laidInstallError != nil {
		return laidInstallError
	}
	if unused == "" {
		// A copy, never a link to root's: correctPreparedNodeTypes rewrites @types/node in place, and root's install
		// is the proof job's own. The copy is deliberately unbounded, since node_modules is small, while npm keeps
		// its 90 s limit.
		if copyTreeError := copyTree(laid, filepath.Join(api, "node_modules")); copyTreeError != nil {
			return fmt.Errorf("provision adamic/language/api: copy %s: %w", laid, copyTreeError)
		}
		// The checkout's own apply.py reads the copy before anything corrects it, against the checkout's own
		// lockfile and pin, so a copy that lost an entry, a mode or a link fails here rather than checking types.
		copied, packagesDigestError := packagesDigest(tree, tool)
		if packagesDigestError != nil {
			return fmt.Errorf("provision adamic/language/api: the copy of %s: %w", laid, packagesDigestError)
		}
		if copied != pin {
			return fmt.Errorf(
				"provision adamic/language/api: the copy of %s hashes to %s, not the pin %s",
				laid,
				copied,
				pin,
			)
		}
	} else {
		// npm is the gates' own, found as a build's tools are (ADAMIC_TOOLS, then PATH), since a house box's default
		// `PATH` has none (Pupa, #sa5ptyj); execute runs it under toolchain.Environment, whose `PATH` also finds the
		// node it needs, with the box's own npm configuration (npmConfiguration).
		npm, toolError := tool("npm")
		if toolError != nil {
			return fmt.Errorf(
				"provision adamic/language/api: %w; the install laid at %s was not used: %s",
				toolError,
				laid,
				unused,
			)
		}
		var logs []string
		if !npmConfigures(os.Environ(), "npm_config_logs_dir") {
			// npm writes its logs under its cache unless told otherwise, and a sealed box's image cache is read-only
			// (go/setup/sandboxed-job.sh sets the same for a proof job), so npm is handed a directory of its own.
			directory, temporaryDirectoryError := os.MkdirTemp("", "admission-delta-npm-logs-")
			if temporaryDirectoryError != nil {
				return fmt.Errorf("provision adamic/language/api: no directory for npm's logs: %w",
					temporaryDirectoryError)
			}
			// Ignored: the logs are read only through npm's stderr, which the error below keeps, and a directory left
			// in the temporary directory changes no verdict.
			defer os.RemoveAll(directory)
			logs = []string{"npm_config_logs_dir=" + directory}
		}
		install := executeWith(api, 90*time.Second, logs, npm, "ci", "--ignore-scripts")
		if install.Exit != 0 || install.Error != "" {
			if npmOffline(os.Environ()) {
				// A sealed box's npm installs offline from its image's cache, so a failure there says the image lacks
				// what this checkout's lockfile names, the box's gap: the run is void, and a box whose cache holds it
				// can judge the change.
				return fmt.Errorf(
					"%w: provision adamic/language/api: npm ci offline from this box's npm cache: %s %s; the install "+
						"laid at %s was not used: %s",
					errorVoid,
					install.Error,
					install.Stderr,
					laid,
					unused,
				)
			}
			return fmt.Errorf("provision adamic/language/api: %s %s", install.Error, install.Stderr)
		}
	}
	if verifyNodeTypesError := verifyNodeTypes(api); verifyNodeTypesError != nil {
		return verifyNodeTypesError
	}
	return correctPreparedNodeTypes(api)
}

// npmConfiguration is every entry of environment that configures npm (npm_config_*, in any case), for the npm that
// provisions a checkout. A sealed box's image names its npm cache and turns npm offline this way (NPM_CONFIG_CACHE,
// npm_config_offline=true, go/progress/block_report/environment.sh), and toolchain.Environment passes none of it, so
// without them npm looked for a cache under the job's empty home and then the network, which a sealed box has none of
// (J-7qwt5t3: getaddrinfo EAI_AGAIN registry.npmjs.org). npm checks every package against the lockfile's integrity,
// so where it reads one from never changes what it installs.
func npmConfiguration(environment []string) []string {
	var configuration []string
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToLower(name), "npm_config_") {
			configuration = append(configuration, entry)
		}
	}
	return configuration
}

// npmConfigures says whether environment sets npm's setting name (npm_config_*, read in any case) to a value.
func npmConfigures(environment []string, name string) bool {
	for _, entry := range npmConfiguration(environment) {
		key, value, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, name) && value != "" {
			return true
		}
	}
	return false
}

// npmOffline says whether environment turns npm offline, as npm reads npm_config_offline in any case.
func npmOffline(environment []string) bool {
	offline := false
	for _, entry := range npmConfiguration(environment) {
		name, value, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, "npm_config_offline") {
			// npm reads its environment in order, so of two spellings the later one stands.
			offline = value == "true"
		}
	}
	return offline
}

// laidInstall reads api's pin and says why the install laid at <root>/adamic/language/api/node_modules (stage3/ in a
// revision from before the layout move) is not the one it pins, or "" when root's own apply.py digests it to that
// pin. A reason sends the checkout to npm; only a failed read of the
// checkout's own files is an error.
func laidInstall(
	root, api string,
	tool func(name string) (string, error),
) (pin, unused string, laidInstallError error) {
	pinned, readError := os.ReadFile(filepath.Join(api, "node_modules.sha256"))
	if os.IsNotExist(readError) {
		return "", "this checkout pins no install (it has no adamic/language/api/node_modules.sha256)", nil
	} else if readError != nil {
		return "", "", readError
	}
	pin = strings.TrimSpace(string(pinned))
	laid := filepath.Join(root, "adamic/language", "api")
	if _, statError := os.Stat(filepath.Join(laid, "node_modules")); os.IsNotExist(statError) {
		return pin, "it is absent", nil
	} else if statError != nil {
		return pin, statError.Error(), nil
	}
	// A fast precheck only, saving a digest that can't match: equal lockfiles still leave the pin to the digest.
	lockfile, readError := os.ReadFile(filepath.Join(api, "package-lock.json"))
	if readError != nil {
		return "", "", readError
	}
	if laidLockfile, readError := os.ReadFile(
		filepath.Join(laid, "package-lock.json"),
	); readError != nil || !bytes.Equal(laidLockfile, lockfile) {
		return pin, "its package-lock.json is not this checkout's", nil
	}
	digest, packagesDigestError := packagesDigest(root, tool)
	if packagesDigestError != nil {
		return pin, packagesDigestError.Error(), nil
	}
	if digest != pin {
		return pin, fmt.Sprintf("digest %s is not the pin %s", digest, pin), nil
	}
	return pin, "", nil
}

// packagesDigest is <tree>/adamic/language/apply.py --packages-digest (stage3/ in a revision from before the layout
// move, revisionPath): the digest of the api install beside it, which also refuses an install that is not <tree>'s
// own lockfile's. The digest lives in apply.py alone, never in a Go
// copy that could drift from it.
func packagesDigest(tree string, tool func(name string) (string, error)) (string, error) {
	python, toolError := tool("python3")
	if toolError != nil {
		return "", toolError
	}
	script := filepath.Join(tree, filepath.FromSlash(revisionPath(tree, "adamic/language/apply.py")))
	digest := execute(tree, 60*time.Second, python, script, "--packages-digest")
	if digest.Exit != 0 || digest.Error != "" {
		return "", fmt.Errorf("%s --packages-digest: %s %s", script, digest.Error, strings.TrimSpace(digest.Stderr))
	}
	return strings.TrimSpace(digest.Stdout), nil
}

// copyInstall copies the install at source to target, which must not exist yet: directories, regular files with
// their modes, and symlinks as symlinks with their own target text, so node_modules/.bin's relative links resolve
// inside target. A source that is itself a link (a runner's linked node_modules) is copied as the tree it names,
// as apply.py's os.walk reads it. Every copied file is owner-writable whatever the source's mode, since
// correctPreparedNodeTypes rewrites the copy's @types/node: Loom's door lays the install as read-only hard links to
// the box's one install (#t7b148j, J-2yma76w), and the digest reads only a file's executable bit, so the pin holds.
func copyInstall(source, target string) error {
	resolved, resolveSymlinksError := filepath.EvalSymlinks(source)
	if resolveSymlinksError != nil {
		return resolveSymlinksError
	}
	return filepath.WalkDir(resolved, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(resolved, path)
		if relativePathError != nil {
			return relativePathError
		}
		destination := filepath.Join(target, relative)
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			link, readLinkError := os.Readlink(path)
			if readLinkError != nil {
				return readLinkError
			}
			return os.Symlink(link, destination)
		case entry.IsDir():
			// Owner-writable while it fills; a directory's mode is in no digest.
			return os.Mkdir(destination, info.Mode().Perm()|0o700)
		case entry.Type().IsRegular():
			return copyFile(path, destination, info.Mode().Perm()|0o200)
		}
		return fmt.Errorf("%s is neither a file, a directory nor a symlink", path)
	})
}

func copyFile(source, target string, mode fs.FileMode) error {
	from, openError := os.Open(source)
	if openError != nil {
		return openError
	}
	// Ignored: from is only read, so once the copy is checked a failed close loses nothing it wrote.
	defer from.Close()
	to, openError := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if openError != nil {
		return openError
	}
	if _, copyError := io.Copy(to, from); copyError != nil {
		// Ignored: the copy's failure is what this returns, and the half-written target fails the run with it.
		to.Close()
		return copyError
	}
	if closeError := to.Close(); closeError != nil {
		return closeError
	}
	// OpenFile's mode passes through the umask, and the executable bit is in the pin's digest.
	return os.Chmod(target, mode)
}
func verifyNodeTypes(api string) error {
	path := filepath.Join(api, "node_modules", "@types", "node", "package.json")
	data, readError := os.ReadFile(path)
	if readError != nil {
		return readError
	}
	var pin struct {
		Name    string
		Version string
	}
	if decodeError := json.Unmarshal(data, &pin); decodeError != nil {
		return decodeError
	}
	if pin.Name != "@types/node" || pin.Version != "25.3.3" {
		return fmt.Errorf("want @types/node 25.3.3, found %s %s", pin.Name, pin.Version)
	}
	_, statError := os.Stat(filepath.Join(filepath.Dir(path), "index.d.ts"))
	return statError
}

// Either road lays the untouched publication first. The stock checker then sees the
// same host corrections as Adamic's bundled checker, never a second row list.
func correctPreparedNodeTypes(api string) error {
	files, nodeHostAxiomFilesError := load.NodeHostAxiomFiles()
	if nodeHostAxiomFilesError != nil {
		return nodeHostAxiomFilesError
	}
	for _, file := range files {
		name := filepath.Join(api, "node_modules", "@types", "node", filepath.FromSlash(file))
		published, readError := os.ReadFile(name)
		if readError != nil {
			return readError
		}
		corrected, correctNodeHostAxiomsError := load.CorrectNodeHostAxioms(file, string(published))
		if correctNodeHostAxiomsError != nil {
			return correctNodeHostAxiomsError
		}
		if writeError := os.WriteFile(name, []byte(corrected), 0o600); writeError != nil {
			return writeError
		}
	}
	return nil
}
