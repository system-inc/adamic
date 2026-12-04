// This file is not built here. gitignore_test.go lays it into cohere's own package,
// cohere/internal/gitignore, with `go test -overlay`, so that it can call cohere's matcher and cohere's
// test helper writeTree exactly as cohere's tests do, without a byte of the submodule changing. The
// generator and git corpus readers cohere's tests held at 5360753e are copied in below, since cohere
// has since replaced its live differentials with recordings.
//
// It has two jobs, chosen by the request ADAMIC_PORT_REQUEST names:
//
//   - generate: lay out every tree the port is asked about on disk and describe it, with every query, as
//     JSON: cohere's semantic tree, its refusals, generated trees from cohere's own generator, real
//     trees, and git's t0008 fixture with the answers git's script states; and every glob case: cohere's
//     documented rules and git's t3070 corpus with the answers its script states.
//   - answer: decide every query with Go cohere, and match every glob, writing the lines the port's
//     main.ts writes.

package gitignore

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// adamicRequest is what gitignore_test.go asks.
type adamicRequest struct {
	Mode      string   `json:"mode"`
	Scratch   string   `json:"scratch"`
	Seed      int64    `json:"seed"`
	Generated int      `json:"generated"`
	GitSource string   `json:"gitSource"`
	RealTrees []string `json:"realTrees"`
	Largest   bool     `json:"largest"`
	Cases     string   `json:"cases"`
	Output    string   `json:"output"`

	// Git is the git a generate request makes its trees repositories with, and GitEnvironment what it runs under:
	// adamic's internal/toolchain's git and GitEnvironment, which this side of the module boundary can't import, so a
	// tree is never made by whatever git is first on PATH.
	Git            string   `json:"git"`
	GitEnvironment []string `json:"gitEnvironment"`
}

// adamicCases is every tree and glob the port is asked about, and every message it sums.
type adamicCases struct {
	Trees    []adamicTree     `json:"trees"`
	Patterns []adamicPatterns `json:"patterns"`
	Globs    []adamicGlob     `json:"globs"`
	Digests  []adamicDigest   `json:"digests"`
}

// adamicDigest is one message the port sums as its index reader sums an index's body, by Format, "sha1" or
// "sha256", held to crypto/sha1 and crypto/sha256.
type adamicDigest struct {
	Format string `json:"format"`
	Text   string `json:"text"`
}

// adamicPatterns is a list of lines for CompilePatterns, and the paths to decide by it. git has no word
// for a list that is not a file, so these are Go cohere's and the port's alone.
type adamicPatterns struct {
	Name    string        `json:"name"`
	Lines   []string      `json:"lines"`
	Queries []adamicQuery `json:"queries"`
}

// adamicTree is one working tree: where it is on disk, what of it the matcher reads, and the paths to
// decide. Git says how git's answers are had: "run" to run git check-ignore on the tree, "script" when
// Expected holds the answers git's own test script states, and "" when git has nothing to say (a tree
// cohere refuses).
type adamicTree struct {
	Name     string        `json:"name"`
	Disk     string        `json:"disk"`
	Root     string        `json:"root"`
	Entries  []adamicEntry `json:"entries"`
	Queries  []adamicQuery `json:"queries"`
	Git      string        `json:"git"`
	Expected []string      `json:"expected,omitempty"`
}

type adamicEntry struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Contents string `json:"contents,omitempty"`
	Target   string `json:"target,omitempty"`
}

type adamicQuery struct {
	Path        string `json:"path"`
	IsDirectory bool   `json:"isDirectory"`
}

// adamicGlob is one glob case. Expected is git's answer, "0" or "1", when git's corpus states one.
type adamicGlob struct {
	Pattern  string `json:"pattern"`
	Text     string `json:"text"`
	Path     bool   `json:"path"`
	Expected string `json:"expected,omitempty"`
}

// adamicRoot is the root the port's trees show in messages; Go cohere's own, a directory on disk, is
// written as it in the answers, so the two can be compared byte for byte.
const adamicRoot = "/repository"

// Not parallel: writes the fixed output paths supplied by the environment request.
func TestAdamicPortCases(t *testing.T) {
	requestPath := os.Getenv("ADAMIC_PORT_REQUEST")
	if requestPath == "" {
		t.Skip("ADAMIC_PORT_REQUEST names no request")
	}
	contents, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatal(err)
	}
	var request adamicRequest
	if err := json.Unmarshal(contents, &request); err != nil {
		t.Fatal(err)
	}
	switch request.Mode {
	case "generate":
		cases := adamicGenerate(t, request)
		encoded, err := json.Marshal(cases)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(request.Output, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	case "answer":
		contents, err := os.ReadFile(request.Cases)
		if err != nil {
			t.Fatal(err)
		}
		var cases adamicCases
		if err := json.Unmarshal(contents, &cases); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(request.Output, []byte(adamicAnswer(cases)), 0o644); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("no mode %q", request.Mode)
	}
}

// adamicAnswer is Go cohere's answer to every case, in the lines main.ts writes.
func adamicAnswer(cases adamicCases) string {
	var output strings.Builder
	for _, tree := range cases.Trees {
		fmt.Fprintf(&output, "tree %s\n", tree.Name)
		root, _ := filepath.Abs(tree.Disk)
		shown := func(err error) string {
			message := strings.ReplaceAll(err.Error(), root, adamicRoot)
			if strings.Contains(err.Error(), ErrNestedRepository.Error()) && isNested(err) {
				message += " (nested repository)"
			}
			return message
		}
		matcher, err := New(tree.Disk)
		if err != nil {
			fmt.Fprintf(&output, "error %s\n", shown(err))
			continue
		}
		// The index the matcher read or looked for, and why it read no tracked path from it, "" when it did.
		fallback := ""
		if matcher.IndexFallback() != nil {
			fallback = strings.ReplaceAll(matcher.IndexFallback().Error(), root, adamicRoot)
		}
		fmt.Fprintf(&output, "index\t%s\t%s\n", strings.ReplaceAll(matcher.IndexFile(), root, adamicRoot), fallback)
		for _, query := range tree.Queries {
			ignored, source, err := matcher.IgnoredPath(query.Path, query.IsDirectory)
			if err != nil {
				fmt.Fprintf(&output, "error %s\n", shown(err))
				continue
			}
			fmt.Fprintf(&output, "%s %s\t%s\n", adamicBit(ignored), adamicSource(source), query.Path)
		}

		// The walk: each path through its own directory's matcher, entered from the nearest one entered
		// before, as main.ts's scopeFor does.
		fmt.Fprintf(&output, "walk %s\n", tree.Name)
		scopes := map[string]*Matcher{"": matcher}
		for _, query := range tree.Queries {
			directory := path.Dir(query.Path)
			if directory == "." {
				directory = ""
			}
			ancestor := directory
			entered, found := scopes[ancestor]
			for !found {
				ancestor = path.Dir(ancestor)
				if ancestor == "." {
					ancestor = ""
				}
				entered, found = scopes[ancestor]
			}
			scope := entered
			if ancestor != directory {
				scope, err = entered.Enter(directory)
				if err != nil {
					fmt.Fprintf(&output, "error %s\n", shown(err))
					continue
				}
				scopes[directory] = scope
			}
			ignored, source := scope.Ignored(query.Path, query.IsDirectory)
			excluded, excludedBy := scope.Excluded()
			fmt.Fprintf(&output, "%s %s\t%s\t%s %s\n", adamicBit(ignored), adamicSource(source), query.Path, adamicBit(excluded), adamicSource(excludedBy))
		}
	}
	for _, list := range cases.Patterns {
		fmt.Fprintf(&output, "patterns %s\n", list.Name)
		patterns, err := CompilePatterns(list.Lines, list.Name)
		if err != nil {
			fmt.Fprintf(&output, "error %s\n", err)
			continue
		}
		for _, query := range list.Queries {
			ignored, source := patterns.Ignored(query.Path, query.IsDirectory)
			fmt.Fprintf(&output, "%s %s\t%s\n", adamicBit(ignored), adamicSource(source), query.Path)
		}
	}
	for index, glob := range cases.Globs {
		compiled := compileGlob(glob.Pattern, glob.Path)
		fmt.Fprintf(&output, "glob %d %s\n", index, adamicBit(compiled.matches(glob.Text, glob.Path)))
	}
	for index, digest := range cases.Digests {
		if digest.Format == "sha256" {
			fmt.Fprintf(&output, "digest %d %x\n", index, sha256.Sum256([]byte(digest.Text)))
		} else {
			fmt.Fprintf(&output, "digest %d %x\n", index, sha1.Sum([]byte(digest.Text)))
		}
	}
	return output.String()
}

func isNested(err error) bool {
	for err != nil {
		if err == ErrNestedRepository {
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}

func adamicBit(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

func adamicSource(source Source) string {
	if source.IsZero() {
		return "::"
	}
	return source.String()
}

// adamicGenerate lays out and describes every case.
func adamicGenerate(t *testing.T, request adamicRequest) adamicCases {
	var cases adamicCases
	scratch := request.Scratch

	// cohere's TestTheMatcherFollowsGitignoreSemantics, its tree and its paths.
	semantics := filepath.Join(scratch, "semantics")
	writeTree(t, semantics, map[string]string{
		".gitignore": strings.Join([]string{
			"*.log", "!keep.log", "/anchored", "build/", "docs/generated", "\\#literal", "\\!bang", "trailing   ",
			"escaped\\ ", "**/deep/x", "vendor/", "!vendor/kept", "!kept-by-gitignore",
		}, "\n") + "\n",
		"sub/.gitignore":       "!*.log\nlocal\n/rooted\n",
		"sub/inner/.gitignore": "*.tmp\n",
		"build/":               "",
		"sub/build/":           "",
		"vendor/kept":          "",
		"docs/":                "",
		"sub/inner/":           "",
	})
	adamicGitInit(t, request, semantics, "# a comment\nper-repo\nkept-by-gitignore\n")
	semanticPaths := []adamicQuery{
		{"app.log", false}, {"keep.log", false}, {"sub/app.log", false}, {"anchored", false}, {"sub/anchored", false},
		{"build", true}, {"sub/build", true}, {"docs/generated", false}, {"sub/docs/generated", false},
		{"#literal", false}, {"!bang", false}, {"trailing", false}, {"escaped ", false}, {"deep/x", false},
		{"a/b/deep/x", false}, {"vendor/kept", false}, {"sub/local", false}, {"sub/inner/local", false},
		{"sub/rooted", false}, {"sub/inner/rooted", false}, {"sub/inner/a.tmp", false}, {"sub/a.tmp", false},
		{"per-repo", false}, {"sub/per-repo", false}, {"kept-by-gitignore", false},
	}
	adamicMakeQueries(t, semantics, semanticPaths)
	cases.Trees = append(cases.Trees, adamicDescribe(t, "semantics", semantics, semanticPaths, "run"))
	// The one path the cohere test asks as a file where a directory of the name exists: git is asked
	// about what is on disk, so this one is Go and the port only.
	cases.Trees = append(cases.Trees, adamicDescribe(t, "semantics, build as a file", semantics, []adamicQuery{{"build", false}}, ""))

	// cohere's TestAByteOrderMarkAndCarriageReturnsAreNotPatternText.
	byteOrderMark := filepath.Join(scratch, "byte-order-mark")
	writeTree(t, byteOrderMark, map[string]string{".gitignore": "\xEF\xBB\xBFfirst\r\nsecond\r\n", "first": "", "second": ""})
	adamicGitInit(t, request, byteOrderMark, "")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "byte order mark", byteOrderMark, []adamicQuery{{"first", false}, {"second", false}}, "run"))

	// Bytes, not characters: `?` is one byte, so `??` matches `é`, and a set holds bytes.
	bytesTree := filepath.Join(scratch, "bytes")
	writeTree(t, bytesTree, map[string]string{".gitignore": "/??\n!/[é][é]\n*.ü\n", "é": "", "ab": "", "x": "", "名前.ü": "", "ü": ""})
	adamicGitInit(t, request, bytesTree, "")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "bytes", bytesTree, []adamicQuery{{"é", false}, {"ab", false}, {"x", false}, {"名前.ü", false}, {"ü", false}}, "run"))

	// Only spaces end a pattern: a trailing tab is part of it, as gitignore(5) and cohere say.
	tabs := filepath.Join(scratch, "trailing-tabs")
	writeTree(t, tabs, map[string]string{".gitignore": "tabbed\t\nspaced  \nboth \t\n", "tabbed\t": "", "tabbed": "", "spaced": "", "both \t": "", "both": ""})
	adamicGitInit(t, request, tabs, "")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "trailing tabs", tabs, []adamicQuery{{"tabbed\t", false}, {"tabbed", false}, {"spaced", false}, {"both \t", false}, {"both", false}}, "run"))

	// Paths as a caller may write them, before cleaning: IgnoredPath cleans each, as cohere does.
	unclean := filepath.Join(scratch, "unclean")
	writeTree(t, unclean, map[string]string{".gitignore": "*.log\n/rooted\nsub/*.tmp\n", "sub/.gitignore": "!keep.log\n", "sub/": ""})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "unclean paths", unclean, []adamicQuery{
		{"./a.log", false}, {"sub//b.log", false}, {"sub/../c.log", false}, {"sub/./x.tmp", false}, {"./sub/keep.log", false},
		{"sub/../rooted", false}, {"sub//rooted", false}, {"./sub", true},
	}, ""))

	// An ignore file of exactly 100 MiB is read, as the Go reads one up to and including that size. It
	// makes every cases file over 100 MB, so it's asked only when the request says so.
	if request.Largest {
		largest := filepath.Join(scratch, "largest")
		contents := "big\n#" + strings.Repeat("x", 100<<20-len("big\n#")-1) + "\n"
		writeTree(t, largest, map[string]string{".gitignore": contents, "big": "", "small": ""})
		cases.Trees = append(cases.Trees, adamicDescribe(t, "an ignore file of exactly 100 MiB", largest, []adamicQuery{{"big", false}, {"small", false}}, ""))
	}

	// cohere's TestAnIgnoreFileThatCannotBeReadIsRefused: what cohere refuses, git has no word for.
	link := filepath.Join(scratch, "link")
	writeTree(t, link, map[string]string{"patterns": "x\n", "sub/": ""})
	if err := os.Symlink("../patterns", filepath.Join(link, "sub", ".gitignore")); err != nil {
		t.Fatal(err)
	}
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a symbolic link in the tree", link, []adamicQuery{{"patterns", false}, {"sub/x", false}}, ""))
	nul := filepath.Join(scratch, "nul")
	writeTree(t, nul, map[string]string{".gitignore": "a\x00b\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a NUL byte", nul, []adamicQuery{{"a", false}}, ""))
	notRegular := filepath.Join(scratch, "not-regular")
	writeTree(t, notRegular, map[string]string{"sub/.gitignore/": "", ".gitignore": "*.o\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "an ignore file that is a directory", notRegular, []adamicQuery{{"x.o", false}, {"sub/x.o", false}}, ""))

	// info/exclude lives outside the tree, so git follows a symbolic link to it, and cohere does too:
	// one to a file beside it, and one to nothing, which is no exclude file at all.
	linkedExclude := filepath.Join(scratch, "linked-exclude")
	writeTree(t, linkedExclude, map[string]string{"a.tmp": "", "b.tmp": "", "keep.tmp": ""})
	adamicGitInit(t, request, linkedExclude, "")
	writeTree(t, linkedExclude, map[string]string{".git/exclude-patterns": "*.tmp\n!keep.tmp\n"})
	if err := os.Remove(filepath.Join(linkedExclude, filepath.FromSlash(ExcludeFile))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../exclude-patterns", filepath.Join(linkedExclude, filepath.FromSlash(ExcludeFile))); err != nil {
		t.Fatal(err)
	}
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a linked exclude file", linkedExclude, []adamicQuery{{"a.tmp", false}, {"b.tmp", false}, {"keep.tmp", false}}, "run"))
	danglingExclude := filepath.Join(scratch, "dangling-exclude")
	writeTree(t, danglingExclude, map[string]string{"a.tmp": "", ".gitignore": "b.*\n"})
	adamicGitInit(t, request, danglingExclude, "")
	if err := os.Remove(filepath.Join(danglingExclude, filepath.FromSlash(ExcludeFile))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../no-such-file", filepath.Join(danglingExclude, filepath.FromSlash(ExcludeFile))); err != nil {
		t.Fatal(err)
	}
	cases.Trees = append(cases.Trees, adamicDescribe(t, "an exclude file linked to nothing", danglingExclude, []adamicQuery{{"a.tmp", false}, {"b.tmp", false}}, "run"))

	nested := filepath.Join(scratch, "nested")
	writeTree(t, nested, map[string]string{"nested/.git/HEAD": "ref: refs/heads/main\n", ".gitignore": "*.o\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a nested repository", nested, []adamicQuery{{"x.o", false}, {"nested/x.o", false}}, ""))

	// A `.git` file's git directory (cohere 337697b3c): a worktree's names its own git directory in the main
	// checkout, whose commondir leads to the main checkout's, and the info/exclude the two share is read from
	// there, named by its absolute path as git check-ignore names it. One worktree's `.git` is git's own, with
	// the absolute path git writes, and the other's names the same kind of directory relative to the file.
	mainCheckout := filepath.Join(scratch, "main-checkout")
	writeTree(t, mainCheckout, map[string]string{".gitignore": "*.log\n", "main.go": "package main\n"})
	adamicGitInit(t, request, mainCheckout, "")
	adamicGitIn(t, request, mainCheckout, "add", ".gitignore", "main.go")
	adamicGitIn(t, request, mainCheckout, "commit", "--quiet", "-m", "first")
	writeTree(t, mainCheckout, map[string]string{ExcludeFile: "# shared by every worktree\nsecret.go\n*.tmp\n!keep.tmp\n"})
	worktreeFiles := map[string]string{"secret.go": "", "a.tmp": "", "keep.tmp": "", "x.log": "", "sub/secret.go": "", "sub/b.tmp": ""}
	worktree := filepath.Join(scratch, "worktree")
	adamicGitIn(t, request, mainCheckout, "worktree", "add", "--quiet", worktree)
	writeTree(t, worktree, worktreeFiles)
	// Two files the shared exclude names, tracked in the worktree's own index, as `git add -f` tracks them.
	adamicGitIn(t, request, worktree, "add", "--force", "secret.go", "sub/b.tmp")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a worktree", worktree, adamicWalk(t, worktree), "run"))
	relativeWorktree := filepath.Join(scratch, "relative-worktree")
	adamicGitIn(t, request, mainCheckout, "worktree", "add", "--quiet", relativeWorktree)
	writeTree(t, relativeWorktree, worktreeFiles)
	writeTree(t, relativeWorktree, map[string]string{".git": "gitdir: ../main-checkout/.git/worktrees/relative-worktree\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a worktree whose .git names its git directory relatively", relativeWorktree, adamicWalk(t, relativeWorktree), "run"))

	// A `.git` file naming a git directory with no commondir, as a submodule's or a separated clone's does:
	// its own info/exclude is the one read.
	separated := filepath.Join(scratch, "separated")
	writeTree(t, separated, map[string]string{".gitignore": "*.log\n", "a.log": "", "b.tmp": "", "c.go": ""})
	adamicGitIn(t, request, scratch, "init", "--quiet", "--separate-git-dir", filepath.Join(scratch, "separated-git-directory"), separated)
	writeTree(t, filepath.Join(scratch, "separated-git-directory"), map[string]string{"info/exclude": "*.tmp\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a separate git directory", separated, adamicWalk(t, separated), "run"))

	// A `.git` file that names no git directory, which git refuses and cohere reads as no exclude file and no
	// index.
	pointerless := filepath.Join(scratch, "pointerless")
	writeTree(t, pointerless, map[string]string{".git": "not a pointer\n", ".gitignore": "*.log\n", "a.log": "", "b.go": ""})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a .git file naming no git directory", pointerless, adamicWalk(t, pointerless), ""))

	// Indexes git wrote, read in process (cohere 37c35a174): at versions 2, 3 and 4, in a SHA-1 and a SHA-256
	// repository, and with index.skipHash's checksum of zeros. adamicIndexedRepository says what each tracks.
	for _, plan := range []struct {
		name, directory, objectFormat, configuration string
		version                                      int
		skipHash                                     bool
	}{
		{name: "an index at version 2", directory: "version-2", objectFormat: "sha1", version: 2},
		{name: "an index at version 3", directory: "version-3", objectFormat: "sha1", version: 3},
		{name: "an index at version 4", directory: "version-4", objectFormat: "sha1", version: 4},
		{name: "a SHA-256 index at version 2", directory: "sha256-version-2", objectFormat: "sha256", version: 2},
		// The object format in a config git reads as cohere does, though no git writes it so: a section in
		// capitals with its key on the same line, and a quoted value before a comment.
		{name: "a SHA-256 index at version 4", directory: "sha256-version-4", objectFormat: "sha256", version: 4, configuration: "[core]\n\trepositoryformatversion = 1\n[EXTENSIONS] objectFormat = \"sha256\" ; set by hand\n"},
		{name: "an index with no checksum", directory: "skip-hash", objectFormat: "sha1", version: 2, skipHash: true},
	} {
		root := filepath.Join(scratch, "index", plan.directory)
		adamicIndexedRepository(t, request, root, plan.objectFormat, plan.version, plan.skipHash)
		if plan.configuration != "" {
			writeTree(t, root, map[string]string{".git/config": plan.configuration})
		}
		cases.Trees = append(cases.Trees, adamicDescribe(t, plan.name, root, adamicEveryPath(t, root), "run"))
	}

	// Indexes cohere's reader falls back from, deciding by the ignore files alone and saying why: a split index, a
	// sparse one, and three git never writes, a checksum cut short, a required extension git does not know, and a
	// version past 4, the last two with their checksums made again, so each holds the one fault. git is asked
	// without its index, which is how cohere reads them.
	split := filepath.Join(scratch, "index", "split")
	adamicIndexedRepository(t, request, split, "sha1", 2, false)
	adamicGitIn(t, request, split, "update-index", "--split-index")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a split index", split, adamicEveryPath(t, split), "no-index"))

	// Every file tracked, so the sparse checkout leaves nothing of its own outside the cone.
	sparse := filepath.Join(scratch, "index", "sparse")
	writeTree(t, sparse, map[string]string{".gitignore": "*.log\n", "inside/a.log": "", "inside/b.go": "", "outside/c.log": "", "outside/d.go": ""})
	adamicGitIn(t, request, sparse, "init", "--quiet")
	adamicGitIn(t, request, sparse, "update-index", "--add", "--", ".gitignore", "inside/a.log", "inside/b.go", "outside/c.log", "outside/d.go")
	adamicGitIn(t, request, sparse, "commit", "--quiet", "-m", "first")
	adamicGitIn(t, request, sparse, "sparse-checkout", "init", "--cone", "--sparse-index")
	adamicGitIn(t, request, sparse, "sparse-checkout", "set", "inside")
	cases.Trees = append(cases.Trees, adamicDescribe(t, "a sparse index", sparse, adamicEveryPath(t, sparse), "no-index"))

	for _, fault := range []struct {
		name, directory string
		damage          func(contents []byte) []byte
	}{
		{name: "an index whose checksum does not match", directory: "checksum", damage: func(contents []byte) []byte {
			contents[len(contents)-1] ^= 0xff
			return contents
		}},
		{name: "an index holding a required extension git does not know", directory: "extension", damage: func(contents []byte) []byte {
			end := len(contents) - sha1.Size
			body := contents[:end:end]
			return adamicChecksummed(append(body, "abcd\x00\x00\x00\x00"...))
		}},
		{name: "an index at version 5", directory: "version-5", damage: func(contents []byte) []byte {
			binary.BigEndian.PutUint32(contents[4:8], 5)
			end := len(contents) - sha1.Size
			return adamicChecksummed(contents[:end:end])
		}},
	} {
		root := filepath.Join(scratch, "index", fault.directory)
		adamicIndexedRepository(t, request, root, "sha1", 2, false)
		indexPath := filepath.Join(root, ".git", "index")
		contents, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(indexPath, fault.damage(contents), 0o644); err != nil {
			t.Fatal(err)
		}
		cases.Trees = append(cases.Trees, adamicDescribe(t, fault.name, root, adamicEveryPath(t, root), "no-index"))
	}

	// An object format git writes no index in, which git refuses to read the repository in.
	unknownFormat := filepath.Join(scratch, "index", "unknown-format")
	adamicIndexedRepository(t, request, unknownFormat, "sha1", 2, false)
	writeTree(t, unknownFormat, map[string]string{".git/config": "[core]\n\trepositoryformatversion = 1\n[extensions]\n\tobjectFormat = sha512\n"})
	cases.Trees = append(cases.Trees, adamicDescribe(t, "an index in an object format git does not write", unknownFormat, adamicEveryPath(t, unknownFormat), ""))

	// cohere's TestTheMatcherAgreesWithGitOnGeneratedTrees, with its generator (adamicGenerateTree) and a
	// fixed seed.
	// Each has a real index, as cohere's recorded generated trees do: about a quarter of its files tracked whatever
	// the patterns say, drawn from a source of the tree's own so the trees are the ones the seed made before, and
	// written at version 2, 3 or 4 in turn. Every path below it is asked, those in a directory a rule excludes too,
	// where a tracked file reads not ignored.
	random := rand.New(rand.NewSource(request.Seed))
	for index := 0; index < request.Generated; index++ {
		root := filepath.Join(scratch, fmt.Sprintf("generated-%d", index))
		exclude := adamicGenerateTree(t, random, root)
		adamicGitInit(t, request, root, exclude)
		adamicTrackSome(t, request, rand.New(rand.NewSource(request.Seed+int64(index))), root, 2+index%3)
		cases.Trees = append(cases.Trees, adamicDescribe(t, fmt.Sprintf("generated %d (seed %d)", index, request.Seed), root, adamicEveryPath(t, root), "run"))
	}

	// CompilePatterns, which cohere's tests do not ask about: each generated tree's root ignore file read
	// as a list, asked about every path of its tree, and the lines it refuses, with the quoting its
	// refusal uses.
	for _, generated := range cases.Trees {
		if !strings.HasPrefix(generated.Name, "generated ") {
			continue
		}
		for _, entry := range generated.Entries {
			if entry.Path == IgnoreFileName && entry.Kind == "File" {
				cases.Patterns = append(cases.Patterns, adamicPatterns{Name: "list of " + generated.Name, Lines: strings.Split(entry.Contents, "\n"), Queries: generated.Queries})
			}
		}
	}
	cases.Patterns = append(cases.Patterns,
		adamicPatterns{Name: "house ignore", Lines: []string{"# generated", "*.generated.ts", "!keep.generated.ts", "vendor/", "", "/rooted\r"},
			Queries: []adamicQuery{{"a/b.generated.ts", false}, {"keep.generated.ts", false}, {"vendor", true}, {"vendor", false}, {"rooted", false}, {"a/rooted", false},
				{"./a/b.generated.ts", false}, {"a//keep.generated.ts", false}, {"x/../keep.generated.ts", false}, {"vendor/", true}, {"./vendor", true}, {"a/../rooted", false}, {"a//rooted", false}}},
		adamicPatterns{Name: "a newline", Lines: []string{"fine", "not\tfine\n"}},
		adamicPatterns{Name: "a NUL byte", Lines: []string{"a\x00b"}},
		adamicPatterns{Name: "quoted", Lines: []string{"\"q\" \\ \a\b\f\r\v\x01\x1f\x7f é 🌍\n"}},
	)

	// cohere's TestTheMatcherAgreesWithGitOnRealTrees.
	for _, root := range request.RealTrees {
		cases.Trees = append(cases.Trees, adamicDescribe(t, "real "+filepath.Base(root), root, adamicWalk(t, root), "run"))
	}

	// cohere's TestGitCheckIgnoreCorpus: t0008's fixture, and the answers its script states.
	if request.GitSource != "" {
		cases.Trees = append(cases.Trees, adamicCheckIgnoreCorpus(t, request.GitSource, filepath.Join(scratch, "t0008")))
	}

	// cohere's TestGlobFollowsTheDocumentedRules, its cases with their answers.
	for _, documented := range []struct {
		pattern, text string
		path, want    bool
	}{
		{"foo", "foo", true, true}, {"foo", "fo", true, false}, {"f?o", "fxo", true, true}, {"f?o", "f/o", true, false},
		{"f?o", "f/o", false, true}, {"*.go", "main.go", true, true}, {"*.go", "a/main.go", true, false},
		{"*.go", "a/main.go", false, true}, {"a/*/c", "a/b/c", true, true}, {"a/*/c", "a/b/x/c", true, false},
		{"**/foo", "foo", true, true}, {"**/foo", "x/y/foo", true, true}, {"**/foo/bar", "x/foo/bar", true, true},
		{"abc/**", "abc/x", true, true}, {"abc/**", "abc/x/y", true, true}, {"abc/**", "abc", true, false},
		{"a/**/b", "a/b", true, true}, {"a/**/b", "a/x/b", true, true}, {"a/**/b", "a/x/y/b", true, true},
		{"a/**/b", "a/xb", true, false}, {"foo**/bar", "foo/bar", true, true}, {"foo**/bar", "foox/bar", true, true},
		{"foo**/bar", "foo/x/bar", true, false}, {"**foo", "x/foo", true, false}, {"[abc]", "b", true, true},
		{"[!abc]", "b", true, false}, {"[^abc]", "d", true, true}, {"[a-c]x", "bx", true, true}, {"[]]", "]", true, true},
		{"[a-]", "-", true, true}, {"[[:digit:]]", "7", true, true}, {"[[:digit:]]", "x", true, false},
		{"[[:nosuchclass:]]", "x", true, false}, {"[/]", "/", true, false}, {"[/]", "/", false, true},
		{"[abc", "[abc", true, false}, {`\*`, "*", true, true}, {`\*`, "x", true, false}, {`\a`, "a", true, true},
		{`foo\`, "foo", true, false}, {"*a*a*a*a*a*a*a*a*b", strings.Repeat("a", 200), true, false},
	} {
		cases.Globs = append(cases.Globs, adamicGlob{Pattern: documented.pattern, Text: documented.text, Path: documented.path, Expected: adamicBit(documented.want)})
	}

	// Every [:class:] fnmatch defines, against the bytes at each end of every class's ranges and just
	// past them, as a path and as a base name; and escaped range ends.
	classTexts := []string{"\x01", "\x08", "\t", "\n", "\v", "\r", "\x1f", " ", "!", "/", "0", "9", ":", "@", "A", "F", "G", "Z", "[", "`", "a", "f", "g", "z", "{", "~", "\x7f", "é"}
	for _, class := range []string{"alnum", "alpha", "blank", "cntrl", "digit", "graph", "lower", "print", "punct", "space", "upper", "xdigit"} {
		for _, text := range classTexts {
			for _, path := range []bool{true, false} {
				cases.Globs = append(cases.Globs, adamicGlob{Pattern: "[[:" + class + ":]]", Text: text, Path: path}, adamicGlob{Pattern: "[![:" + class + ":]]", Text: text, Path: path})
			}
		}
	}
	for _, pattern := range []string{`[a-\z]`, `[\a-c]`, `[a-\]]`, `[\]-a]`, `[!a-\z]`, `[\--\/]`} {
		for _, text := range []string{"a", "m", "z", "\\", "]", "^", "-", ".", "/", "{"} {
			cases.Globs = append(cases.Globs, adamicGlob{Pattern: pattern, Text: text, Path: false})
		}
	}

	// The sums the index reader checks a checksum with, on short messages first: the standard's own test
	// messages, "" and "abc" and the 448-bit one, messages either side of the lengths where the padding takes a
	// second block (55, 56 and 64 bytes) and of a whole block, one outside ASCII, and one of several blocks.
	for _, text := range []string{
		"", "abc", "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq", strings.Repeat("a", 55),
		strings.Repeat("a", 56), strings.Repeat("a", 63), strings.Repeat("a", 64), strings.Repeat("a", 65),
		"\u540d\u524d \U0001f600", strings.Repeat("0123456789abcdef", 41),
	} {
		cases.Digests = append(cases.Digests, adamicDigest{Format: "sha1", Text: text}, adamicDigest{Format: "sha256", Text: text})
	}

	// cohere's TestGitWildmatchCorpus: t3070's case-sensitive columns, with and without WM_PATHNAME.
	if request.GitSource != "" {
		script, err := os.ReadFile(filepath.Join(request.GitSource, "t", "t3070-wildmatch.sh"))
		if err != nil {
			t.Fatal(err)
		}
		for _, arguments := range adamicMatchLines(t, string(script)) {
			text, pattern := arguments[len(arguments)-2], arguments[len(arguments)-1]
			cases.Globs = append(cases.Globs,
				adamicGlob{Pattern: pattern, Text: text, Path: true, Expected: arguments[0]},
				adamicGlob{Pattern: pattern, Text: text, Path: false, Expected: arguments[2]})
		}
	}
	return cases
}

// adamicGitInit makes root a repository, as cohere's differential does, and writes its info/exclude
// when there is one to write. git init writes an exclude of comments of its own, which is kept, as it is
// what a clone holds. The git is the request's, under the request's environment and root as its home.
func adamicGitInit(t *testing.T, request adamicRequest, root string, exclude string) {
	t.Helper()
	if request.Git == "" {
		t.Fatal("the request names no git to make repositories with")
	}
	command := exec.Command(request.Git, "init", "--quiet", root)
	command.Env = append(append([]string(nil), request.GitEnvironment...), "HOME="+root)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v\n%s", root, err, output)
	}
	if exclude != "" {
		writeTree(t, root, map[string]string{ExcludeFile: exclude})
	}
}

// adamicGitIn runs the request's git in directory, under the request's environment and directory as its home, with
// an author of its own, so a commit needs nothing of the machine's configuration. It fails the test with git's words
// when git fails.
func adamicGitIn(t *testing.T, request adamicRequest, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command(request.Git, append([]string{
		"-c", "user.name=adamic", "-c", "user.email=adamic@example.invalid", "-c", "commit.gpgsign=false",
		"-c", "init.defaultBranch=main",
	}, arguments...)...)
	command.Dir = directory
	command.Env = append(append([]string(nil), request.GitEnvironment...), "HOME="+directory)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(arguments, " "), directory, err, output)
	}
	return string(output)
}

// adamicGitInput is adamicGitIn with input on git's standard input.
func adamicGitInput(t *testing.T, request adamicRequest, directory string, input string, arguments ...string) string {
	t.Helper()
	command := exec.Command(request.Git, arguments...)
	command.Dir = directory
	command.Env = append(append([]string(nil), request.GitEnvironment...), "HOME="+directory)
	command.Stdin = strings.NewReader(input)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(arguments, " "), directory, err, output)
	}
	return string(output)
}

// adamicIndexedFiles is the tree an indexed repository holds, and adamicIndexedTracked the paths its index tracks:
// files a pattern excludes, as `git add -f` tracks them, beside their untracked neighbors; a file inside a directory
// a pattern excludes, beside one that isn't tracked and a directory holding nothing tracked; a path with a space and
// one outside ASCII; and four paths under one long directory, whose shared prefix is what version 4 compresses.
var adamicIndexedFiles = map[string]string{
	".gitignore": "*.log\nbuild/\n!keep.log\n", "main.go": "package main\n", "debug.log": "", "forced.log": "",
	"keep.log": "", "build/kept.go": "", "build/loose.go": "", "build/deep/inner.go": "", "build/deep/loose.go": "",
	"build/cache/blob": "", "path with space.log": "", "\u540d\u524d.log": "", "intended.log": "", "conflicted.log": "",
	"shared/prefix/with/a/long/directory/name/alpha.log": "", "shared/prefix/with/a/long/directory/name/beta.log": "",
	"shared/prefix/with/a/long/directory/name/gamma.go": "", "shared/prefix/with/a/long/directory/other.log": "",
}

var adamicIndexedTracked = []string{
	".gitignore", "main.go", "forced.log", "keep.log", "build/kept.go", "build/deep/inner.go", "path with space.log",
	"\u540d\u524d.log", "shared/prefix/with/a/long/directory/name/alpha.log", "shared/prefix/with/a/long/directory/name/gamma.go",
	"shared/prefix/with/a/long/directory/other.log",
}

// adamicIndexedRepository writes adamicIndexedFiles into root, makes it a repository in objectFormat, tracks
// adamicIndexedTracked with git update-index, which reads each path literally, and writes the index at version.
// From version 3 the index also holds what makes git write that version, the extended flags of an intent-to-add
// entry and a skip-worktree one, and a path in conflict at three stages, which is tracked once. skipHash writes the
// index with index.skipHash, whose checksum is zeros.
func adamicIndexedRepository(t *testing.T, request adamicRequest, root string, objectFormat string, version int, skipHash bool) {
	t.Helper()
	writeTree(t, root, adamicIndexedFiles)
	adamicGitIn(t, request, root, "init", "--quiet", "--object-format="+objectFormat)
	var writing []string
	if skipHash {
		writing = []string{"-c", "index.skipHash=true"}
	}
	adamicGitIn(t, request, root, append(append(append([]string(nil), writing...), "update-index", "--add", "--"), adamicIndexedTracked...)...)
	if version >= 3 {
		blob := strings.TrimSpace(adamicGitIn(t, request, root, "hash-object", "-w", "main.go"))
		var stages strings.Builder
		for stage := 1; stage <= 3; stage++ {
			fmt.Fprintf(&stages, "100644 %s %d\tconflicted.log\n", blob, stage)
		}
		adamicGitInput(t, request, root, stages.String(), "update-index", "--index-info")
		adamicGitIn(t, request, root, "add", "--intent-to-add", "--force", "intended.log")
		adamicGitIn(t, request, root, "update-index", "--skip-worktree", "build/kept.go")
	}
	adamicGitIn(t, request, root, append(append([]string(nil), writing...), "update-index", "--index-version", strconv.Itoa(version))...)
}

// adamicTrackSome tracks about a quarter of the files below root, ignored or not, each read literally by git
// update-index, so `star*` is the file of that name, and writes the index at version. At version 3 the first is
// marked skip-worktree, whose extended flag is what makes git write that version. A tree whose draw tracks nothing
// keeps having no index, which cohere reads as nothing tracked yet.
func adamicTrackSome(t *testing.T, request adamicRequest, random *rand.Rand, root string, version int) {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		if !entry.Type().IsRegular() || random.Intn(4) != 0 {
			return nil
		}
		relative, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		return
	}
	adamicGitInput(t, request, root, strings.Join(paths, "\x00")+"\x00", "update-index", "--add", "-z", "--stdin")
	if version == 3 {
		adamicGitIn(t, request, root, "update-index", "--skip-worktree", "--", paths[0])
	}
	adamicGitIn(t, request, root, "update-index", "--index-version", strconv.Itoa(version))
}

// adamicChecksummed is an index's body with the SHA-1 checksum git writes after it.
func adamicChecksummed(body []byte) []byte {
	sum := sha1.Sum(body)
	return append(body, sum[:]...)
}

// adamicMakeQueries makes each queried path that is not there yet, a directory or an empty file, so
// git is asked about what the query says.
func adamicMakeQueries(t *testing.T, root string, queries []adamicQuery) {
	t.Helper()
	for _, query := range queries {
		full := filepath.Join(root, filepath.FromSlash(query.Path))
		if _, err := os.Lstat(full); err == nil {
			continue
		}
		if query.IsDirectory {
			writeTree(t, root, map[string]string{query.Path + "/": ""})
		} else {
			writeTree(t, root, map[string]string{query.Path: ""})
		}
	}
}

// adamicWalk is compareWithGit's walk: every path below root, not entering a nested repository or a
// directory the matcher excludes, whose own entries are still asked about.
// adamicNestedRepository reports whether directory is a repository of its own, which a real tree's walk leaves to
// that repository, as git does: it holds .git, or, in a Loom runner's source, which carries no .git (#cyasrr4), the
// tree's .tracked manifest records it as one (.tracked/<its path>/HEAD, as adamic's internal/tracked reads it).
func adamicNestedRepository(directory string) bool {
	if _, err := os.Lstat(filepath.Join(directory, ".git")); err == nil {
		return true
	}
	for root := filepath.Dir(directory); ; root = filepath.Dir(root) {
		if info, err := os.Stat(filepath.Join(root, ".tracked")); err == nil && info.IsDir() {
			relative, err := filepath.Rel(root, directory)
			if err != nil {
				return false
			}
			_, err = os.Stat(filepath.Join(root, ".tracked", relative, "HEAD"))
			return err == nil
		}
		if filepath.Dir(root) == root {
			return false
		}
	}
}

func adamicWalk(t *testing.T, root string) []adamicQuery {
	t.Helper()
	matcher, err := New(root)
	if err != nil {
		t.Fatalf("%s: %v", root, err)
	}
	var queries []adamicQuery
	var walk func(scope *Matcher, directory string)
	walk = func(scope *Matcher, directory string) {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			relative := joinRelative(directory, name)
			if name == ".git" {
				continue
			}
			isDirectory := entry.Type()&fs.ModeType == fs.ModeDir
			if isDirectory && adamicNestedRepository(filepath.Join(root, filepath.FromSlash(relative))) {
				continue
			}
			queries = append(queries, adamicQuery{relative, isDirectory})
			if isDirectory {
				if excluded, _ := scope.Excluded(); excluded {
					continue
				}
				child, err := scope.Enter(relative)
				if err != nil {
					t.Fatalf("%s: %v", root, err)
				}
				walk(child, relative)
			}
		}
	}
	walk(matcher, "")
	return queries
}

// adamicEveryPath is every path below root, in the walk's order, outside `.git` and any repository nested in it:
// adamicWalk's paths, and those below a directory a rule excludes, where the index may track a path the walk would
// not ask about.
func adamicEveryPath(t *testing.T, root string) []adamicQuery {
	t.Helper()
	var queries []adamicQuery
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil || full == root {
			return err
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		isDirectory := entry.Type()&fs.ModeType == fs.ModeDir
		if isDirectory && adamicNestedRepository(full) {
			return filepath.SkipDir
		}
		queries = append(queries, adamicQuery{filepath.ToSlash(relative), isDirectory})
		return nil
	})
	if err != nil {
		t.Fatalf("%s: %v", root, err)
	}
	return queries
}

// adamicDescribe is one tree as the port reads it: every `.gitignore` and `.git` entry in every
// directory below root, not entering `.git` itself, and info/exclude when `.git` is a directory.
func adamicDescribe(t *testing.T, name string, root string, queries []adamicQuery, git string) adamicTree {
	t.Helper()
	tree := adamicTree{Name: name, Disk: root, Root: adamicRoot, Queries: queries, Git: git}
	add := func(relative string) {
		full := filepath.Join(root, filepath.FromSlash(relative))
		info, err := os.Lstat(full)
		if err != nil {
			return
		}
		entry := adamicEntry{Path: relative}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(full)
			if err != nil {
				t.Fatal(err)
			}
			entry.Kind, entry.Target = "SymbolicLink", target
		case info.IsDir():
			entry.Kind = "Directory"
		case info.Mode().IsRegular():
			contents, err := os.ReadFile(full)
			if err != nil {
				t.Fatal(err)
			}
			entry.Kind, entry.Contents = "File", string(contents)
		default:
			entry.Kind = "Other"
		}
		tree.Entries = append(tree.Entries, entry)
	}
	var visit func(directory string)
	visit = func(directory string) {
		add(joinRelative(directory, IgnoreFileName))
		add(joinRelative(directory, ".git"))
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() == ".git" || entry.Type()&fs.ModeType != fs.ModeDir {
				continue
			}
			visit(joinRelative(directory, entry.Name()))
		}
	}
	visit("")
	if info, err := os.Stat(filepath.Join(root, ".git")); err == nil && info.IsDir() {
		add(ExcludeFile)
		// A linked exclude file is read through its link, so what it points to is part of the tree too.
		if target, err := os.Readlink(filepath.Join(root, filepath.FromSlash(ExcludeFile))); err == nil && !filepath.IsAbs(target) {
			add(path.Clean(path.Join(path.Dir(ExcludeFile), filepath.ToSlash(target))))
		}
	}
	sort.Slice(tree.Entries, func(left, right int) bool { return tree.Entries[left].Path < tree.Entries[right].Path })
	return tree
}

// adamicCheckIgnoreCorpus is TestGitCheckIgnoreCorpus's fixture and its expectations, as one tree whose
// answers are the ones t0008 states, skipping what that test skips.
func adamicCheckIgnoreCorpus(t *testing.T, source string, root string) adamicTree {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(source, "t", "t0008-ignores.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Split(string(contents), "\n")
	adamicBuildCheckIgnoreFixture(t, root, script)

	var queries []adamicQuery
	var expected []string
	seen := map[string]bool{}
	for _, expectation := range adamicCheckIgnoreExpectations(t, script) {
		switch {
		case strings.Contains(expectation.file, "global_excludes"):
			continue
		case expectation.indexMode && strings.Contains(expectation.path, "ignored-but-in-index"):
			continue
		}
		resolved := path.Clean(path.Join(expectation.directory, expectation.path))
		if resolved == "." || seen[resolved] {
			continue
		}
		seen[resolved] = true
		info, statError := os.Lstat(filepath.Join(root, filepath.FromSlash(resolved)))
		queries = append(queries, adamicQuery{resolved, statError == nil && info.IsDir()})
		if expectation.file == "" {
			expected = append(expected, fmt.Sprintf("0 ::\t%s", resolved))
			continue
		}
		ignored := !strings.HasPrefix(expectation.pattern, "!")
		expected = append(expected, fmt.Sprintf("%s %s:%s:%s\t%s", adamicBit(ignored), expectation.file, expectation.line, expectation.pattern, resolved))
	}
	tree := adamicDescribe(t, "t0008", root, queries, "script")
	tree.Expected = expected
	return tree
}

// What follows is cohere 5360753e's own, copied byte for byte but for the adamic prefix on each name, so
// that the cases stay the ones cohere's tests asked: generateTree, writeTreeTolerant, generatePatterns and
// escapeName from internal/gitignore/differential_test.go; matchLines and shellWords from glob_test.go;
// and checkIgnoreExpectation, its expressions, checkIgnoreExpectations and buildCheckIgnoreFixture from
// check_ignore_corpus_test.go. cohere has since replaced the live differentials and git's corpora with
// recorded trees and cases of its own (a23026e0, 91380dc6): five generated trees at seeds of their own,
// where 40 are generated here at the request's seed, and none of git's t0008 or t3070.

// adamicGenerateTree writes a random tree with random ignore files under root, and returns patterns for its
// info/exclude, written once git has made the repository, or "" for none.
func adamicGenerateTree(test *testing.T, random *rand.Rand, root string) string {
	test.Helper()
	names := []string{"a", "b", "ab", "abc", "x.log", "y.tmp", "build", "out", "node_modules", "keep",
		"#hash", "!bang", "sp ace", "trail ", "star*", "q?", "br[ack]et", "back\\slash", "deep", "Dot.go", ".hidden"}
	var directories = []string{""}
	files := map[string]string{}
	for count := 0; count < 12+random.Intn(20); count++ {
		parent := directories[random.Intn(len(directories))]
		name := names[random.Intn(len(names))]
		if random.Intn(3) == 0 && strings.Count(parent, "/") < 4 {
			directory := joinRelative(parent, name)
			files[directory+"/"] = ""
			directories = append(directories, directory)
			continue
		}
		files[joinRelative(parent, name)] = ""
	}
	for _, directory := range directories {
		if random.Intn(2) == 0 {
			files[joinRelative(directory, IgnoreFileName)] = adamicGeneratePatterns(random, names)
		}
	}
	adamicWriteTreeTolerant(test, root, files)
	if random.Intn(2) == 0 {
		return adamicGeneratePatterns(random, names)
	}
	return ""
}

// adamicWriteTreeTolerant writes a generated tree, skipping a file whose name a directory already took.
func adamicWriteTreeTolerant(test *testing.T, root string, files map[string]string) {
	test.Helper()
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		full := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			// Ignored: a file that already took this name keeps it, the tolerance this writer exists for.
			_ = os.MkdirAll(full, 0o755)
			continue
		}
		if createDirectoryError := os.MkdirAll(filepath.Dir(full), 0o755); createDirectoryError != nil {
			continue
		}
		if info, statError := os.Stat(full); statError == nil && info.IsDir() {
			continue
		}
		if writeError := os.WriteFile(full, []byte(files[name]), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// adamicGeneratePatterns writes an ignore file's worth of lines from every construct: literals, `*`, `?`, sets,
// `**` in each position, anchoring, trailing slashes, negation, escapes, comments, blank lines and
// trailing spaces.
func adamicGeneratePatterns(random *rand.Rand, names []string) string {
	pieces := []string{"*", "?", "**", "[ab]", "[!a]", "[a-c]", "[[:alpha:]]", "\\*", "\\?", "*.log", "*.tmp"}
	var lines []string
	for count := 0; count < 1+random.Intn(8); count++ {
		var segments []string
		for segment := 0; segment < 1+random.Intn(3); segment++ {
			if random.Intn(2) == 0 {
				segments = append(segments, pieces[random.Intn(len(pieces))])
			} else {
				segments = append(segments, adamicEscapeName(names[random.Intn(len(names))]))
			}
		}
		line := strings.Join(segments, "/")
		switch random.Intn(10) {
		case 0:
			line = "/" + line
		case 1:
			line += "/"
		case 2:
			line = "!" + line
		case 3:
			line = "# " + line
		case 4:
			line += "   "
		case 5:
			line += "\\ "
		case 6:
			line = ""
		case 7:
			line += "\r"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

// adamicEscapeName writes a file name as a pattern that matches it literally. Live glob characters come from
// the pieces adamicGeneratePatterns mixes in.
func adamicEscapeName(name string) string {
	var escaped strings.Builder
	for index := 0; index < len(name); index++ {
		character := name[index]
		if strings.IndexByte(`*?[]\!#`, character) >= 0 {
			escaped.WriteByte('\\')
		}
		escaped.WriteByte(character)
	}
	return escaped.String()
}

// adamicMatchLines returns the arguments of every `match` call in t3070 after its function definitions, shell
// quoting undone and continued lines joined.
func adamicMatchLines(test *testing.T, script string) [][]string {
	test.Helper()
	var calls [][]string
	lines := strings.Split(script, "\n")
	for index := 0; index < len(lines); index++ {
		line := lines[index]
		if !strings.HasPrefix(line, "match ") {
			continue
		}
		for strings.HasSuffix(line, `\`) && index+1 < len(lines) {
			index++
			line = line[:len(line)-1] + " " + lines[index]
		}
		words := adamicShellWords(test, strings.TrimPrefix(line, "match "))
		if len(words) != 6 && len(words) != 10 {
			test.Fatalf("t3070 line %d has %d arguments: %q", index+1, len(words), line)
		}
		calls = append(calls, words)
	}
	return calls
}

// adamicShellWords splits a line the way sh does for the quoting t3070 uses: single quotes, double quotes with
// backslash escapes, and unquoted backslashes.
func adamicShellWords(test *testing.T, line string) []string {
	test.Helper()
	var words []string
	var word strings.Builder
	inWord := false
	for index := 0; index < len(line); index++ {
		character := line[index]
		switch {
		case character == ' ' || character == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		case character == '\'':
			closing := strings.IndexByte(line[index+1:], '\'')
			if closing < 0 {
				test.Fatalf("unclosed single quote in %q", line)
			}
			word.WriteString(line[index+1 : index+1+closing])
			index += closing + 1
			inWord = true
		case character == '"':
			index++
			for ; index < len(line) && line[index] != '"'; index++ {
				if line[index] == '\\' && index+1 < len(line) && strings.IndexByte("$`\"\\", line[index+1]) >= 0 {
					index++
				}
				word.WriteByte(line[index])
			}
			if index >= len(line) {
				test.Fatalf("unclosed double quote in %q", line)
			}
			inWord = true
		case character == '\\' && index+1 < len(line):
			index++
			word.WriteByte(line[index])
			inWord = true
		default:
			word.WriteByte(character)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

// adamicCheckIgnoreExpectation is one verbose line t0008 expects check-ignore to print.
type adamicCheckIgnoreExpectation struct {
	file, line, pattern, path string
	directory                 string
	indexMode                 bool
	scriptLine                int
}

var (
	adamicTestStart       = regexp.MustCompile(`^\s*test_expect_success(_multi|_no_index_multi)?\b`)
	adamicChangeDirectory = regexp.MustCompile(`^\s*\(?\s*cd ([^ &)]+) &&`)
	adamicTopLevelHeredoc = regexp.MustCompile(`^cat <<-(\\?)EOF >(\S+)$`)
	adamicReadsFile       = regexp.MustCompile(`<(?:\.\./)?(expected-[a-z]+)\b`)
	adamicVerboseLine     = regexp.MustCompile(`^(::|([^\s:]+):(\d+):([^\t]*))\t(.+)$`)
)

// adamicCheckIgnoreExpectations finds every verbose expectation in the script, with the directory its paths are
// relative to and whether the test runs against the index.
func adamicCheckIgnoreExpectations(test *testing.T, script []string) []adamicCheckIgnoreExpectation {
	test.Helper()
	// Each test's span, the directory it changes into, and whether it reads the index.
	type testSpan struct {
		start, end int
		directory  string
		indexMode  bool
	}
	var tests []testSpan
	for index, line := range script {
		if !adamicTestStart.MatchString(line) || strings.Contains(line, "()") {
			continue
		}
		if len(tests) > 0 {
			tests[len(tests)-1].end = index
		}
		tests = append(tests, testSpan{start: index, end: len(script), indexMode: !strings.Contains(line, "no_index")})
	}
	for index := range tests {
		for _, line := range script[tests[index].start:tests[index].end] {
			if match := adamicChangeDirectory.FindStringSubmatch(line); match != nil {
				tests[index].directory = match[1]
				break
			}
		}
	}
	enclosing := func(line int) *testSpan {
		for index := range tests {
			if line >= tests[index].start && line < tests[index].end {
				return &tests[index]
			}
		}
		return nil
	}

	// A heredoc written at the top level is read by tests after it, until it is written again; its lines
	// are relative to the directory those tests run in.
	heredocDirectory := func(name string, after int) (string, bool, bool) {
		directories := map[string]bool{}
		indexMode := false
		for index := after + 1; index < len(script); index++ {
			if match := adamicTopLevelHeredoc.FindStringSubmatch(script[index]); match != nil && match[2] == name {
				break
			}
			for _, match := range adamicReadsFile.FindAllStringSubmatch(script[index], -1) {
				if match[1] == name {
					if test := enclosing(index); test != nil {
						directories[test.directory] = true
						indexMode = indexMode || test.indexMode
					}
				}
			}
		}
		if len(directories) != 1 {
			return "", false, false
		}
		for directory := range directories {
			return directory, indexMode, true
		}
		return "", false, false
	}

	var expectations []adamicCheckIgnoreExpectation
	heredocEnd, heredocName, heredocUnquoted := -1, "", false
	for index, raw := range script {
		if match := adamicTopLevelHeredoc.FindStringSubmatch(raw); match != nil {
			heredocName, heredocUnquoted = match[2], match[1] == ""
			heredocEnd = index + 1
			for heredocEnd < len(script) && strings.TrimLeft(script[heredocEnd], "\t") != "EOF" {
				heredocEnd++
			}
			continue
		}
		insideHeredoc := index < heredocEnd
		line := strings.TrimSpace(raw)
		if insideHeredoc {
			// A heredoc line is the output itself, quotes and all; an unquoted heredoc undoes `\\` first.
			if heredocUnquoted {
				line = strings.ReplaceAll(line, `\\`, `\`)
			}
		} else {
			// Outside one, an expectation is part of a shell string: drop the quoting around it.
			line = strings.TrimSuffix(strings.TrimSuffix(line, `\`), " ")
			line = strings.TrimSuffix(strings.TrimSuffix(line, " '"), " &&")
			line = strings.TrimPrefix(line, "expect ")
			line = strings.Trim(line, `"'`)
		}
		match := adamicVerboseLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		var directory string
		var indexMode bool
		if insideHeredoc {
			var ok bool
			directory, indexMode, ok = heredocDirectory(heredocName, index)
			if !ok {
				continue
			}
		} else if test := enclosing(index); test != nil {
			directory, indexMode = test.directory, test.indexMode
		} else {
			continue
		}

		paths := []string{match[5]}
		if strings.Contains(match[5], "${subdir}") {
			paths = []string{
				strings.ReplaceAll(match[5], "${subdir}", ""),
				strings.ReplaceAll(match[5], "${subdir}", "a/"),
			}
		}
		for _, expectedPath := range paths {
			if strings.HasPrefix(expectedPath, `"`) {
				unquoted, unquoteError := strconv.Unquote(expectedPath)
				if unquoteError != nil {
					test.Fatalf("t0008 line %d: path %s does not unquote: %v", index+1, expectedPath, unquoteError)
				}
				expectedPath = unquoted
			}
			expectation := adamicCheckIgnoreExpectation{
				path:       expectedPath,
				directory:  directory,
				indexMode:  indexMode,
				scriptLine: index + 1,
			}
			if match[1] != "::" {
				expectation.file, expectation.line, expectation.pattern = match[2], match[3], match[4]
				if strings.HasPrefix(expectation.file, "$") {
					expectation.file = "global_excludes"
				}
			}
			expectations = append(expectations, expectation)
		}
	}
	return expectations
}

// adamicBuildCheckIgnoreFixture rebuilds what t0008's setup test makes: its directories, its link, its nested
// repository and its ignore files. The files it creates only so they exist are not needed: a path's
// answer depends on whether it is a directory, not on whether it exists.
func adamicBuildCheckIgnoreFixture(test *testing.T, root string, script []string) {
	test.Helper()
	start, end := -1, -1
	for index, line := range script {
		if strings.HasPrefix(line, "test_expect_success 'setup'") {
			start = index
		} else if start >= 0 && line == "'" {
			end = index
			break
		}
	}
	if start < 0 || end < 0 {
		test.Fatal("t0008 has no setup test to rebuild the fixture from")
	}

	mustMkdir := func(relative string) {
		if createDirectoryError := os.MkdirAll(
			filepath.Join(root, filepath.FromSlash(relative)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	mustMkdir(".git/info")
	heredoc := regexp.MustCompile(`cat <<-\\EOF >(\S+)`)
	echo := regexp.MustCompile(`echo "([^"]*)" >(\S+)`)
	ignoreFiles := 0
	currentDirectory := ""
	for index := start; index < end; index++ {
		line := strings.TrimSpace(script[index])
		switch {
		case strings.HasPrefix(line, "mkdir -p "):
			for _, directory := range strings.Fields(strings.TrimSuffix(strings.TrimPrefix(line, "mkdir -p "), " &&")) {
				mustMkdir(directory)
			}
		case strings.HasPrefix(line, "ln -s "):
			fields := strings.Fields(line)
			if symlinkError := os.Symlink(
				fields[2],
				filepath.Join(root, filepath.FromSlash(fields[3])),
			); symlinkError != nil {
				test.Fatal(symlinkError)
			}
		case strings.HasPrefix(line, "cd "):
			currentDirectory = strings.TrimSuffix(strings.TrimPrefix(line, "cd "), " &&")
		case strings.HasPrefix(line, "git init"):
			mustMkdir(path.Join(currentDirectory, ".git"))
		case strings.HasPrefix(line, ")"):
			currentDirectory = ""
		case heredoc.MatchString(line):
			target := heredoc.FindStringSubmatch(line)[1]
			var body []string
			for index++; strings.TrimLeft(script[index], "\t") != "EOF"; index++ {
				body = append(body, strings.TrimLeft(script[index], "\t"))
			}
			if strings.Contains(target, "$") {
				continue
			}
			writeTree(test, root, map[string]string{target: strings.Join(body, "\n") + "\n"})
			ignoreFiles++
		case echo.MatchString(line):
			match := echo.FindStringSubmatch(line)
			writeTree(test, root, map[string]string{match[2]: match[1] + "\n"})
			ignoreFiles++
		}
	}
	if ignoreFiles < 4 {
		test.Fatalf("rebuilt only %d ignore files from t0008's setup", ignoreFiles)
	}
}
