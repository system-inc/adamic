package main

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNodeDeclarationsArePinned(test *testing.T) {
	test.Parallel()
	api := test.TempDir()
	dir := filepath.Join(api, "node_modules/@types/node")
	if createDirectoryError := os.MkdirAll(dir, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(filepath.Join(dir, "index.d.ts"), nil, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	metadata := filepath.Join(dir, "package.json")
	if writeError := os.WriteFile(
		metadata,
		[]byte(`{"name":"@types/node","version":"25.3.3"}`),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if verifyNodeTypesError := verifyNodeTypes(api); verifyNodeTypesError != nil {
		test.Fatal(verifyNodeTypesError)
	}
	if writeError := os.WriteFile(
		metadata,
		[]byte(`{"name":"@types/node","version":"24.0.0"}`),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if verifyNodeTypesError := verifyNodeTypes(
		api,
	); verifyNodeTypesError == nil || !strings.Contains(verifyNodeTypesError.Error(), "want @types/node") {
		test.Fatal("wrong declarations accepted", verifyNodeTypesError)
	}
}

// adamic/language/api is provisioned by the gates' own npm, found as a build's tools are, and a box without one is told
// so by name. Mutant: execute runs plain "npm" from the caller's `PATH` again (the sandbox's refusal never appears).
//
// Not parallel: test.Setenv sets the process-wide ADAMIC_SANDBOX and ADAMIC_TOOLS.
func TestProvisioningFindsNpmAsBuildsFindTools(test *testing.T) {
	tree := test.TempDir()
	api := filepath.Join(tree, "adamic/language", "api")
	if createDirectoryError := os.MkdirAll(api, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(filepath.Join(api, "package-lock.json"), []byte("{}\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("ADAMIC_SANDBOX", "1")
	test.Setenv("ADAMIC_TOOLS", test.TempDir())
	prepareCheckoutError := prepareCheckout(test.TempDir(), tree)
	if prepareCheckoutError == nil || !strings.Contains(
		prepareCheckoutError.Error(),
		"provision adamic/language/api: npm: ADAMIC_SANDBOX=1 runs only tools under ADAMIC_TOOLS",
	) ||
		!strings.Contains(prepareCheckoutError.Error(), "was not used: this checkout pins no install") {
		test.Fatalf(
			"provisioning without the gates' npm: %v, want the missing npm and the unused laid install named",
			prepareCheckoutError,
		)
	}
}

func TestPreparedNodeTypesUseHostAxioms(test *testing.T) {
	test.Parallel()
	api := test.TempDir()
	files, nodeHostAxiomFilesError := load.NodeHostAxiomFiles()
	if nodeHostAxiomFilesError != nil {
		test.Fatal(nodeHostAxiomFilesError)
	}
	for _, file := range files {
		published, readError := os.ReadFile(
			filepath.Join("..", "..", "compiler", "load", "node_types", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		name := filepath.Join(api, "node_modules", "@types", "node", file)
		if createDirectoryError := os.MkdirAll(filepath.Dir(name), 0o700); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(name, published, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if correctPreparedNodeTypesError := correctPreparedNodeTypes(api); correctPreparedNodeTypesError != nil {
		test.Fatal(correctPreparedNodeTypesError)
	}
	for _, file := range files {
		published, readError := os.ReadFile(
			filepath.Join("..", "..", "compiler", "load", "node_types", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		want, correctNodeHostAxiomsError := load.CorrectNodeHostAxioms(file, string(published))
		if correctNodeHostAxiomsError != nil {
			test.Fatal(correctNodeHostAxiomsError)
		}
		got, readError := os.ReadFile(filepath.Join(api, "node_modules", "@types", "node", file))
		if readError != nil {
			test.Fatal(readError)
		}
		if string(got) != want {
			test.Fatalf("%s: prepared checker differs from bundled checker", file)
		}
	}
}

// fakeStage3 lays a tree's adaptations as provisioning reads them: the repository's own apply.py and caches.py, beside
// an api whose lockfile names one fake package and @types/node, in the shape apply.py's installed_packages accepts.
func fakeStage3(test *testing.T) string {
	test.Helper()
	tree := test.TempDir()
	api := filepath.Join(tree, "adamic/language", "api")
	if createDirectoryError := os.MkdirAll(api, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	// Reads: adamic/language/apply.py
	// Reads: adamic/language/caches.py
	for _, name := range []string{"apply.py", "caches.py"} {
		data, readError := os.ReadFile(filepath.Join("..", "..", "..", "adamic/language", name))
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := os.WriteFile(filepath.Join(tree, "adamic/language", name), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	files := map[string]string{
		"package.json":      `{"name":"fake","version":"1.0.0","dependencies":{"@types/node":"25.3.3","fake":"1.0.0"}}`,
		"package-lock.json": `{"name":"fake","lockfileVersion":3,"packages":{"":{"name":"fake"},"node_modules/@types/node":{"version":"25.3.3"},"node_modules/fake":{"version":"1.0.0"}}}`,
	}
	for name, text := range files {
		if writeError := os.WriteFile(filepath.Join(api, name), []byte(text+"\n"), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return tree
}

// layInstall lays the install fakeStage3's lockfile names under tree's adamic/language/api/node_modules: npm's hidden
// lockfile, a file, an executable, a nested directory, node_modules/.bin's relative link, and @types/node as published,
// so verifyNodeTypes and correctPreparedNodeTypes accept it.
func layInstall(test *testing.T, tree string) {
	test.Helper()
	modules := filepath.Join(tree, "adamic/language", "api", "node_modules")
	files := map[string]string{
		".package-lock.json":       `{"packages":{"node_modules/@types/node":{"version":"25.3.3"},"node_modules/fake":{"version":"1.0.0"}}}`,
		"fake/package.json":        `{"version":"1.0.0"}`,
		"fake/bin/run.js":          "#!/usr/bin/env node\n",
		"fake/lib/deep/index.js":   "module.exports = 1\n",
		"@types/node/package.json": `{"name":"@types/node","version":"25.3.3"}`,
		"@types/node/index.d.ts":   "",
	}
	hostFiles, nodeHostAxiomFilesError := load.NodeHostAxiomFiles()
	if nodeHostAxiomFilesError != nil {
		test.Fatal(nodeHostAxiomFilesError)
	}
	for _, file := range hostFiles {
		published, readError := os.ReadFile(
			filepath.Join("..", "..", "compiler", "load", "node_types", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		files["@types/node/"+file] = string(published)
	}
	for name, text := range files {
		path := filepath.Join(modules, filepath.FromSlash(name))
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if changeModeError := os.Chmod(filepath.Join(modules, "fake", "bin", "run.js"), 0o755); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(modules, ".bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink("../fake/bin/run.js", filepath.Join(modules, ".bin", "fake")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
}

// pinnedPair is a root with a laid install and a checkout with the same lockfile, both pinning that install's digest
// as the root's own apply.py computes it.
func pinnedPair(test *testing.T) (root, tree, pin string) {
	test.Helper()
	root, tree = fakeStage3(test), fakeStage3(test)
	layInstall(test, root)
	pin, packagesDigestError := packagesDigest(root, toolchain.Path)
	if packagesDigestError != nil {
		test.Fatal(packagesDigestError)
	}
	for _, each := range []string{root, tree} {
		if writeError := os.WriteFile(
			filepath.Join(each, "adamic/language", "api", "node_modules.sha256"),
			[]byte(pin+"\n"),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return root, tree, pin
}

// withoutNpm finds tools as a build does, except npm, which no house box has, so a box with npm still takes the roads
// a house box does.
func withoutNpm(name string) (string, error) {
	if name == "npm" {
		return "", errors.New("npm: not on this box")
	}
	return toolchain.Path(name)
}

// A checkout whose pin is the laid install's digest gets a real copy of it, with its executable bit and its relative
// link, and the host corrections land in the checkout's @types/node, never in the proof job's own. Mutant: a symlink
// instead of a copy (the checkout's node_modules is a link, and the root's @types/node is rewritten).
func TestProvisioningCopiesThePinnedLaidInstall(test *testing.T) {
	test.Parallel()
	root, tree, _ := pinnedPair(test)
	if provisionCheckoutError := provisionCheckout(root, tree, withoutNpm, copyInstall); provisionCheckoutError != nil {
		test.Fatal(provisionCheckoutError)
	}
	modules := filepath.Join(tree, "adamic/language", "api", "node_modules")
	if info, statError := os.Lstat(modules); statError != nil || !info.IsDir() {
		test.Fatalf("the checkout's node_modules is not a directory of its own: %v", statError)
	}
	if link, readLinkError := os.Readlink(
		filepath.Join(modules, ".bin", "fake"),
	); readLinkError != nil || link != "../fake/bin/run.js" {
		test.Fatalf("node_modules/.bin/fake: %q %v, want the relative link kept", link, readLinkError)
	}
	if info, statError := os.Stat(
		filepath.Join(modules, "fake", "bin", "run.js"),
	); statError != nil || info.Mode().Perm()&0o100 == 0 {
		test.Fatalf("fake/bin/run.js lost its executable bit: %v", statError)
	}
	files, nodeHostAxiomFilesError := load.NodeHostAxiomFiles()
	if nodeHostAxiomFilesError != nil {
		test.Fatal(nodeHostAxiomFilesError)
	}
	for _, file := range files {
		published, readError := os.ReadFile(
			filepath.Join("..", "..", "compiler", "load", "node_types", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		laid, readError := os.ReadFile(
			filepath.Join(root, "adamic/language", "api", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		if string(laid) != string(published) {
			test.Fatalf("%s: the laid install was rewritten", file)
		}
		want, correctNodeHostAxiomsError := load.CorrectNodeHostAxioms(file, string(published))
		if correctNodeHostAxiomsError != nil {
			test.Fatal(correctNodeHostAxiomsError)
		}
		got, readError := os.ReadFile(filepath.Join(modules, "@types", "node", file))
		if readError != nil {
			test.Fatal(readError)
		}
		if string(got) != want {
			test.Fatalf("%s: the checkout's copy is not corrected", file)
		}
	}
}

// Loom's door lays the install as read-only hard links to the box's one install, so the laid tree's files can't be
// written (#t7b148j, J-2yma76w): provisioning copies it, makes its own copy writable, still reads the copy as the pin,
// and corrects the copy, leaving the laid files as they were. Mutant: copyInstall keeping the source's mode alone
// (the correction fails with permission denied).
func TestProvisioningCorrectsACopyOfAReadOnlyLay(test *testing.T) {
	test.Parallel()
	root, tree, _ := pinnedPair(test)
	laid := filepath.Join(root, "adamic/language", "api", "node_modules")
	var directories []string
	if walkError := filepath.WalkDir(laid, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			return nil
		case entry.IsDir():
			directories = append(directories, path)
			return nil
		}
		info, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		return os.Chmod(path, info.Mode().Perm()&^0o222)
	}); walkError != nil {
		test.Fatal(walkError)
	}
	for _, directory := range directories {
		if changeModeError := os.Chmod(directory, 0o555); changeModeError != nil {
			test.Fatal(changeModeError)
		}
	}
	// test.TempDir's cleanup needs to remove what it made, so the laid tree is made writable again first.
	test.Cleanup(func() {
		for _, directory := range directories {
			if changeModeError := os.Chmod(directory, 0o755); changeModeError != nil {
				test.Errorf("making %s writable again for test.TempDir's cleanup: %v", directory, changeModeError)
			}
		}
	})
	if provisionCheckoutError := provisionCheckout(root, tree, withoutNpm, copyInstall); provisionCheckoutError != nil {
		test.Fatalf("provisioning from a read-only lay: %v", provisionCheckoutError)
	}
	files, nodeHostAxiomFilesError := load.NodeHostAxiomFiles()
	if nodeHostAxiomFilesError != nil {
		test.Fatal(nodeHostAxiomFilesError)
	}
	for _, file := range files {
		published, readError := os.ReadFile(
			filepath.Join("..", "..", "compiler", "load", "node_types", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		want, correctNodeHostAxiomsError := load.CorrectNodeHostAxioms(file, string(published))
		if correctNodeHostAxiomsError != nil {
			test.Fatal(correctNodeHostAxiomsError)
		}
		got, readError := os.ReadFile(
			filepath.Join(tree, "adamic/language", "api", "node_modules", "@types", "node", file),
		)
		if readError != nil {
			test.Fatal(readError)
		}
		if string(got) != want {
			test.Fatalf("%s: the copy of the read-only lay is not corrected", file)
		}
		if laidText, readError := os.ReadFile(
			filepath.Join(laid, "@types", "node", file),
		); readError != nil || string(laidText) != string(published) {
			test.Fatalf("%s: the read-only lay itself was changed: %v", file, readError)
		}
	}
}

// A laid install that doesn't digest to the checkout's pin is never copied, and a box without npm is told both why npm
// can't install and why the laid install wasn't used. Mutant: copy before checking the digest (the checkout holds a
// node_modules its pin never named).
func TestProvisioningWithoutNpmNamesBothRoads(test *testing.T) {
	test.Parallel()
	root, tree, pin := pinnedPair(test)
	// The laid install moves on after the pin was taken, as a stale or corrupt one does.
	if writeError := os.WriteFile(
		filepath.Join(root, "adamic/language", "api", "node_modules", "fake", "lib", "deep", "index.js"),
		[]byte("module.exports = 2\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	laid, packagesDigestError := packagesDigest(root, toolchain.Path)
	if packagesDigestError != nil {
		test.Fatal(packagesDigestError)
	}
	provisionCheckoutError := provisionCheckout(root, tree, withoutNpm, copyInstall)
	if provisionCheckoutError == nil ||
		!strings.Contains(provisionCheckoutError.Error(), "provision adamic/language/api: npm: not on this box") ||
		!strings.Contains(provisionCheckoutError.Error(), "digest "+laid+" is not the pin "+pin) {
		test.Fatalf(
			"provisioning with a mismatched laid install and no npm: %v, want both roads named",
			provisionCheckoutError,
		)
	}
	if _, statError := os.Lstat(
		filepath.Join(tree, "adamic/language", "api", "node_modules"),
	); !os.IsNotExist(statError) {
		test.Fatalf("a laid install the pin doesn't name was copied: %v", statError)
	}
}

// The checkout's own apply.py reads the copy before anything corrects it, so a copy that loses an entry fails loud
// rather than having its types checked. Mutant: skip the copied tree's digest check (provisioning succeeds on a copy
// that lost node_modules/.bin's link).
func TestProvisioningVerifiesTheCopy(test *testing.T) {
	test.Parallel()
	root, tree, pin := pinnedPair(test)
	dropLink := func(source, target string) error {
		if copyInstallError := copyInstall(source, target); copyInstallError != nil {
			return copyInstallError
		}
		return os.Remove(filepath.Join(target, ".bin", "fake"))
	}
	provisionCheckoutError := provisionCheckout(root, tree, withoutNpm, dropLink)
	if provisionCheckoutError == nil ||
		!strings.Contains(provisionCheckoutError.Error(), "hashes to") ||
		!strings.Contains(provisionCheckoutError.Error(), "not the pin "+pin) {
		test.Fatalf(
			"a copy without node_modules/.bin's link: %v, want the copy's digest refused",
			provisionCheckoutError,
		)
	}
}

// fakeNpm writes a stand-in npm into a directory of its own and answers a tool lookup that finds it, every other tool
// found as a build finds it. The stand-in writes its arguments and its whole environment to <directory>/npm-ran, and
// "logs directory made" when npm_config_logs_dir names a directory that exists, then lays the install template holds
// into the directory it runs in, or, with no template, fails as an offline npm whose cache lacks a package does.
func fakeNpm(test *testing.T, template string) (tool func(name string) (string, error), ran string) {
	test.Helper()
	directory := test.TempDir()
	ran = filepath.Join(directory, "npm-ran")
	script := "#!/bin/sh\necho \"$@\" > '" + ran + "'\n/usr/bin/env >> '" + ran + "'\n" +
		"if [ -d \"$npm_config_logs_dir\" ]; then echo 'logs directory made' >> '" + ran + "'; fi\n"
	if template == "" {
		script += "echo 'npm error code ENOTCACHED' >&2\nexit 1\n"
	} else {
		script += "exec /bin/cp -R '" + filepath.Join(template, "adamic/language", "api", "node_modules") +
			"' node_modules\n"
	}
	stand := filepath.Join(directory, "npm")
	if writeError := child_guard.WriteProgram(stand, []byte(script)); writeError != nil {
		test.Fatal(writeError)
	}
	return func(name string) (string, error) {
		if name == "npm" {
			return stand, nil
		}
		return toolchain.Path(name)
	}, ran
}

// On a sealed box, as Loom's integrate road is, no install is laid in the invoking repository, so npm provisions the
// checkout, and it runs with the box's own npm configuration: the image's cache and offline, never the network
// (J-7qwt5t3, EAI_AGAIN). npm is handed a logs directory of its own, made first, unless the box names one, since it
// writes its logs under the cache otherwise and the image's is read-only. An offline install that fails is the box's
// gap, so the run is void; one that runs online fails as before. Mutants: npm's environment without npmConfiguration
// (the stand-in reads no cache), no logs directory made (the stand-in sees none), and the offline failure unwrapped
// (the run is not void).
//
// Not parallel: test.Setenv sets the process-wide npm configuration.
func TestProvisioningInstallsWithTheBoxsNpmConfiguration(test *testing.T) {
	_, tree, _ := pinnedPair(test)
	cache := test.TempDir()
	test.Setenv("NPM_CONFIG_CACHE", cache)
	test.Setenv("npm_config_offline", "true")
	// Unset as the integrate road has it, whatever the box running the test names; Setenv restores it after.
	test.Setenv("npm_config_logs_dir", "")
	if unsetError := os.Unsetenv("npm_config_logs_dir"); unsetError != nil {
		test.Fatal(unsetError)
	}
	root := fakeStage3(test)
	template := fakeStage3(test)
	layInstall(test, template)
	installs, ran := fakeNpm(test, template)
	if provisionCheckoutError := provisionCheckout(root, tree, installs, copyInstall); provisionCheckoutError != nil {
		test.Fatalf("provisioning by an offline npm that installs: %v", provisionCheckoutError)
	}
	said, readError := os.ReadFile(ran)
	if readError != nil {
		test.Fatalf("npm never ran: %v", readError)
	}
	lines := strings.Split(string(said), "\n")
	if lines[0] != "ci --ignore-scripts" {
		test.Fatalf("npm ran with %q, want ci --ignore-scripts", lines[0])
	}
	for _, want := range []string{"NPM_CONFIG_CACHE=" + cache, "npm_config_offline=true"} {
		if !strings.Contains(string(said), "\n"+want+"\n") {
			test.Fatalf("npm's environment lacks %s:\n%s", want, said)
		}
	}
	if !strings.Contains(string(said), "\nnpm_config_logs_dir=/") ||
		!strings.Contains(string(said), "\nlogs directory made\n") {
		test.Fatalf("npm was handed no logs directory that exists:\n%s", said)
	}
	if verifyNodeTypesError := verifyNodeTypes(
		filepath.Join(tree, "adamic/language", "api"),
	); verifyNodeTypesError != nil {
		test.Fatalf("the installed checkout: %v", verifyNodeTypesError)
	}

	given := test.TempDir()
	test.Setenv("npm_config_logs_dir", given)
	_, lacking, _ := pinnedPair(test)
	fails, failed := fakeNpm(test, "")
	provisionCheckoutError := provisionCheckout(root, lacking, fails, copyInstall)
	if !errors.Is(provisionCheckoutError, errorVoid) ||
		!strings.Contains(provisionCheckoutError.Error(), "ENOTCACHED") ||
		!strings.Contains(provisionCheckoutError.Error(), "was not used: it is absent") {
		test.Fatalf(
			"an offline npm whose cache lacks a package: %v, want a void run naming both roads",
			provisionCheckoutError,
		)
	}
	failedSaid, readError := os.ReadFile(failed)
	if readError != nil {
		test.Fatalf("npm never ran: %v", readError)
	}
	if strings.Count(string(failedSaid), "npm_config_logs_dir=") != 1 ||
		!strings.Contains(string(failedSaid), "\nnpm_config_logs_dir="+given+"\n") {
		test.Fatalf("npm's logs directory, the box naming %s:\n%s", given, failedSaid)
	}

	test.Setenv("npm_config_offline", "false")
	_, online, _ := pinnedPair(test)
	provisionCheckoutError = provisionCheckout(root, online, fails, copyInstall)
	if provisionCheckoutError == nil || errors.Is(provisionCheckoutError, errorVoid) {
		test.Fatalf("an online npm that fails: %v, want a failure that is not void", provisionCheckoutError)
	}
}
