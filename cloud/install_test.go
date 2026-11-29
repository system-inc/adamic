package cloud

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/toolchain"
)

// install.sh installs a release only once its asset's sha256 matches the asset's own SHA256SUMS line and the checked
// binary's --version names the version: it moves the binary to <root>/<version>/adamic and points <bin>/adamic at it.
// A refusal at any step leaves an earlier install and its link as they were, and no exit leaves a temporary file in the
// root. The test runs `sh install.sh` under t.TempDir roots, a HOME of their own among them, against releases laid as
// <releases>/download/v<version>/: a stand-in asset under this machine's asset name, a #!/bin/sh script that prints
// `adamic <version> (abc)` as a release binary's --version does, and a SHA256SUMS naming all three assets, this
// machine's last. A case that names a version reads them as a file:// directory (ADAMIC_RELEASES=file://<releases>). A
// case that installs the latest needs the redirect install.sh reads its tag from, so it reads them from an httptest
// server on loopback, as GitHub serves them: /latest answers 302 to <server>/tag/<latest>, and /download/ serves the
// laid files, a missing one 404. Where a case has an earlier install, a good install of 0.7.4123 named by its version
// runs first. Proxy settings are dropped, so curl reaches the loopback server itself.
//
// Mutants: the sha256 check removed (red on the line that doesn't match, which installs 0.7.4124 and moves the link);
// the check moved after the move and the link (red on the same case, its link at 0.7.4124 and 0.7.4124 in the root);
// the asset's line read as SHA256SUMS' first (red on both good installs, refused as a mismatch); a missing line taken
// as a pass (`[ -n "$expected" ] ||` made `:`, red on the SHA256SUMS with no line, which then says mismatch, not
// that there is no line); the version comparison removed (red on both installs whose binary reports another, which
// install 0.7.4123); the comparison held for a named version alone, as before latest read its tag (red on the latest
// whose binary reports another); latest read as the asset's own redirect instead, from <releases>/latest/download/
// (red on the good install of the latest and every latest refusal but the missing asset's, since /latest/download/
// answers 404 and the run refuses saying it could not fetch); the tag shape check removed (red on
// the latest whose v tag isn't a version, which then says it could not fetch download/v0.7.next; the tag with no v is
// refused by the other arm either way); the leading v kept (red on the
// exact install named v0.7.4123, refused as a bad argument); the version shape check removed (red on the binary that
// names no version, refused only as not the version asked for); --fail dropped from the downloads (red on the missing
// asset, whose 404 page is saved and checked as the asset, saying mismatch); curl's failure unchecked (`|| fail` made
// `|| true`, red on the missing asset, which then says mismatch); the EXIT trap dropped (red on every case that gets as
// far as the downloads, a .download-* left in the root); the temporary link left beside the link (`mv -f` made `cp -P`,
// red on both good installs); the chmod dropped (red on both good installs, the binary refusing to run); usage exiting 1
// (red on both bad arguments).
func TestInstallInstallsOnlyACheckedRelease(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	asset := installAsset(t)
	unmatched := func(name string) func(string) string {
		return func(string) string { return strings.Repeat("0", 64) + "  " + name + "\n" }
	}
	for _, test := range []struct {
		name string
		// arguments are install.sh's; latest is the last segment of /latest's redirect, for a case with no arguments,
		// read from the loopback server, or "" for a case read as a file:// directory; laid is the version whose
		// download directory holds the release; reports is the version the release's asset prints, or "" where the
		// release has no asset; sums is the release's SHA256SUMS given the asset's own line, or nil for all three assets'
		// lines; earlier runs a good install of 0.7.4123 first; exit is install.sh's, said what it says, and installed
		// the version it installs and links, or "" for none.
		arguments []string
		latest    string
		laid      string
		reports   string
		sums      func(line string) string
		earlier   bool
		exit      int
		said      string
		installed string
	}{
		{"a good install of the latest", nil, "v0.7.4123", "0.7.4123", "0.7.4123", nil, false, 0, "isn't on your PATH", "0.7.4123"},
		{"an exact install named with its v", []string{"v0.7.4123"}, "", "0.7.4123", "0.7.4123", nil, false, 0, "installed adamic 0.7.4123 at ",
			"0.7.4123"},
		{"an exact install whose binary reports another", []string{"0.7.4124"}, "", "0.7.4124", "0.7.4123", nil, false, 1,
			"asked for 0.7.4124, but the release's " + asset + " says it is 0.7.4123", ""},
		{"a latest whose binary reports another", nil, "v0.7.4124", "0.7.4124", "0.7.4123", nil, false, 1,
			"the latest release is v0.7.4124, but the release's " + asset + " says it is 0.7.4123", ""},
		{"a latest whose tag isn't one", nil, "nightly", "0.7.4123", "0.7.4123", nil, false, 1, "/tag/nightly', whose last segment isn't a release tag", ""},
		{"a latest whose v tag isn't a version", nil, "v0.7.next", "0.7.4123", "0.7.4123", nil, false, 1, "/tag/v0.7.next', whose last segment isn't a release tag", ""},
		{"a SHA256SUMS line that doesn't match", nil, "v0.7.4124", "0.7.4124", "0.7.4124", unmatched(asset), true, 1, "sha256 mismatch for " + asset, ""},
		{"a SHA256SUMS with no line for the asset", nil, "v0.7.4124", "0.7.4124", "0.7.4124", unmatched("adamic-plan9-amd64"), true, 1,
			"SHA256SUMS has no line for " + asset, ""},
		{"a release missing the asset", nil, "v0.7.4123", "0.7.4123", "", nil, false, 1, "could not fetch http://", ""},
		{"a binary that names no version", []string{"0.7.4123"}, "", "0.7.4123", "dev", nil, false, 1, "--version doesn't name a version", ""},
		{"a bad argument", []string{"latest"}, "", "0.7.4123", "0.7.4123", nil, false, 2, "usage: sh install.sh", ""},
		{"two arguments", []string{"0.7.4123", "0.7.4124"}, "", "0.7.4123", "0.7.4123", nil, false, 2, "usage: sh install.sh", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			home, releases, root, bin := filepath.Join(directory, "home"), filepath.Join(directory, "releases"), filepath.Join(directory, "root"),
				filepath.Join(directory, "bin")
			if err := os.Mkdir(home, 0o755); err != nil {
				t.Fatal(err)
			}
			if test.earlier {
				layInstallRelease(t, releases, "0.7.4123", asset, "0.7.4123", nil)
				if said, exit := runInstall(t, script, directory, home, "file://"+releases, root, bin, "0.7.4123"); exit != 0 {
					t.Fatalf("want the earlier install to exit 0, got %d:\n%s", exit, said)
				}
			}
			layInstallRelease(t, releases, test.laid, asset, test.reports, test.sums)
			served := "file://" + releases
			if test.latest != "" {
				served = serveInstallReleases(t, releases, test.latest)
			}
			said, exit := runInstall(t, script, directory, home, served, root, bin, test.arguments...)
			if exit != test.exit {
				t.Fatalf("want install.sh to exit %d, got %d:\n%s", test.exit, exit, said)
			}
			if !strings.Contains(said, test.said) {
				t.Errorf("want %q said, got:\n%s", test.said, said)
			}
			linked := test.installed
			var versions []string
			if test.earlier {
				versions = append(versions, "0.7.4123")
				if linked == "" {
					linked = "0.7.4123"
				}
			}
			if test.installed != "" && !slices.Contains(versions, test.installed) {
				versions = append(versions, test.installed)
			}
			// The root holds the version directories installed and nothing else: no temporary file, and no version a
			// refusal laid
			entries, err := os.ReadDir(root)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			var held []string
			for _, entry := range entries {
				held = append(held, entry.Name())
			}
			if strings.Join(held, " ") != strings.Join(versions, " ") {
				t.Errorf("the root holds %q, want %q:\n%s", held, versions, said)
			}
			// The link's directory holds the link and nothing else: the temporary link renamed over it is gone.
			if entries, err := os.ReadDir(bin); err == nil {
				for _, entry := range entries {
					if entry.Name() != "adamic" {
						t.Errorf("the link's directory holds %s, want only adamic:\n%s", entry.Name(), said)
					}
				}
			}
			link := filepath.Join(bin, "adamic")
			if linked == "" {
				if _, err := os.Lstat(link); !os.IsNotExist(err) {
					t.Errorf("want no link at %s, but it reads as there or unreadable (%v)", link, err)
				}
				return
			}
			target, err := os.Readlink(link)
			if err != nil {
				t.Fatalf("want %s a link to %s's binary: %v\n%s", link, linked, err, said)
			}
			if !filepath.IsAbs(target) {
				t.Errorf("the link names %s, want an absolute path", target)
			}
			want := filepath.Join(root, linked, "adamic")
			resolved, err := filepath.EvalSymlinks(link)
			if err != nil {
				t.Fatalf("the link %s -> %s resolves to nothing: %v", link, target, err)
			}
			resolvedWant, err := filepath.EvalSymlinks(want)
			if err != nil {
				t.Fatalf("%s wasn't installed: %v\n%s", want, err, said)
			}
			if resolved != resolvedWant {
				t.Errorf("the link points at %s, want %s:\n%s", target, want, said)
			}
			// The linked binary runs, and is the one its directory names
			command := toolchain.Command(link, "--version")
			if command.Err != nil {
				t.Fatal(command.Err)
			}
			output, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("%s --version: %v\n%s", link, err, output)
			}
			if first, _, _ := strings.Cut(string(output), "\n"); first != "adamic "+linked+" (abc)" {
				t.Errorf("%s --version says %q, want adamic %s (abc)", link, first, linked)
			}
		})
	}
}

// A file at the link's place, an older hand install say, is left as it is and nothing is installed or downloaded, as
// `adamic upgrade` refuses it (cmd/adamic/upgrade.go:linkReplaceable). Mutant: the refusal narrowed to a directory again,
// so the rename replaces the file (red: the file holds the link's target, and 0.7.4123 is in the root).
func TestInstallLeavesAFileAtTheLinkAlone(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	asset := installAsset(t)
	directory := t.TempDir()
	home, releases, root, bin := filepath.Join(directory, "home"), filepath.Join(directory, "releases"), filepath.Join(directory, "root"),
		filepath.Join(directory, "bin")
	for _, made := range []string{home, bin} {
		if err := os.Mkdir(made, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	held := []byte("#!/bin/sh\necho 'adamic installed by hand'\n")
	link := filepath.Join(bin, "adamic")
	if err := os.WriteFile(link, held, 0o755); err != nil {
		t.Fatal(err)
	}
	layInstallRelease(t, releases, "0.7.4123", asset, "0.7.4123", nil)
	said, exit := runInstall(t, script, directory, home, "file://"+releases, root, bin, "0.7.4123")
	if exit != 1 || !strings.Contains(said, "is a file or directory, not a link, so it is left as it is") {
		t.Fatalf("want install.sh to refuse the file at %s with exit 1, got %d:\n%s", link, exit, said)
	}
	if content, err := os.ReadFile(link); err != nil || string(content) != string(held) {
		t.Errorf("the file at %s was changed (%v):\n%s", link, err, content)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("the root holds %d entries, want none: nothing is downloaded before the refusal", len(entries))
	}
}

// installAsset is the release asset install.sh fetches on this machine, named as install.sh names it from uname -s and
// uname -m. Every machine these tests run on is one a release is built for; any other fails here by name, rather than
// skipping, since install.sh would refuse it before any case could run.
func installAsset(t *testing.T) string {
	t.Helper()
	system := map[string]string{"darwin": "darwin", "linux": "linux"}[runtime.GOOS]
	architecture := map[string]string{"arm64": "arm64", "amd64": "amd64"}[runtime.GOARCH]
	asset := "adamic-" + system + "-" + architecture
	if system == "" || architecture == "" || asset == "adamic-darwin-amd64" {
		t.Fatalf("releases carry no asset for %s/%s, so install.sh refuses this machine by name and no case can run here", runtime.GOOS, runtime.GOARCH)
	}
	return asset
}

// layInstallRelease lays version's release under releases/download/v<version> as install.sh fetches one: the asset,
// where reports isn't "", a #!/bin/sh stand-in printing `adamic <reports> (abc)`, written without its executable bit as
// a download has none, and SHA256SUMS, sums given the asset's own line, or where sums is nil a line for each of the
// three assets with the asset's last.
func layInstallRelease(t *testing.T, releases, version, asset, reports string, sums func(line string) string) {
	t.Helper()
	directory := filepath.Join(releases, "download", "v"+version)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("#!/bin/sh\necho 'adamic " + reports + " (abc)'\n")
	digest := sha256.Sum256(content)
	line := hex.EncodeToString(digest[:]) + "  " + asset + "\n"
	if reports != "" {
		if err := os.WriteFile(filepath.Join(directory, asset), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	listing := ""
	if sums != nil {
		listing = sums(line)
	} else {
		for _, other := range []string{"adamic-darwin-arm64", "adamic-linux-amd64", "adamic-linux-arm64"} {
			if other != asset {
				otherDigest := sha256.Sum256([]byte(other))
				listing += hex.EncodeToString(otherDigest[:]) + "  " + other + "\n"
			}
		}
		listing += line
	}
	if err := os.WriteFile(filepath.Join(directory, "SHA256SUMS"), []byte(listing), 0o644); err != nil {
		t.Fatal(err)
	}
}

// serveInstallReleases serves the releases laid under releases from a loopback server, as GitHub serves a repository's:
// /latest answers 302 to <server>/tag/<latest>, and /download/ serves the files under releases/download, a missing
// one 404. It returns the server's address, closed when the test ends.
func serveInstallReleases(t *testing.T, releases, latest string) string {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/latest", func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, server.URL+"/tag/"+latest, http.StatusFound)
	})
	mux.Handle("/download/", http.FileServer(http.Dir(releases)))
	return server.URL
}

// runInstall runs `sh install.sh <arguments>` in directory against the releases served at served, installing under root
// and linking in bin, with home as HOME so nothing reaches the real one and no proxy between curl and a loopback
// server, and returns what it said and its exit.
func runInstall(t *testing.T, script, directory, home, served, root, bin string, arguments ...string) (string, int) {
	t.Helper()
	command := toolchain.CommandIn(directory, "sh", append([]string{script}, arguments...)...)
	if command.Err != nil {
		t.Fatal(command.Err)
	}
	environment := command.Env
	if environment == nil {
		environment = os.Environ()
	}
	kept := make([]string, 0, len(environment)+4)
	for _, variable := range environment {
		name, _, _ := strings.Cut(variable, "=")
		switch name {
		case "HOME", "ADAMIC_RELEASES", "ADAMIC_INSTALL_ROOT", "ADAMIC_BIN", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "http_proxy",
			"https_proxy", "no_proxy", "all_proxy":
		default:
			kept = append(kept, variable)
		}
	}
	command.Env = append(kept, "HOME="+home, "ADAMIC_RELEASES="+served, "ADAMIC_INSTALL_ROOT="+root, "ADAMIC_BIN="+bin)
	output, err := command.CombinedOutput()
	said := string(output)
	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			t.Fatalf("sh install.sh: %v\n%s", err, said)
		}
		return said, exitError.ExitCode()
	}
	return said, 0
}
