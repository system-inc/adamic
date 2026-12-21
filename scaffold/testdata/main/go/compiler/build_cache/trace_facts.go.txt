package build_cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type traceFacts struct {
	root, cache, trace, goRoot, goCache, goModules, goTelemetry, nativeRuntimes, tools, home string
	roots, caches, temporary, kernel, system, buildLogs                                      []string
	searched, executables                                                                    map[string]bool
	// userCache is the user cache directory (os.UserCacheDir), a place of its own where the job puts it outside the
	// home: a sealed job's is /run/loom-scratch/cache (#7k79mkn), so deeperPlaceHolds holds it apart from /run.
	userCache string
	// toolsSpellings are the tools root's other spellings (toolsPlaces less the root itself, longest first): a read
	// through one is the root's read, so a probe under ~/.adamic-tools keys as one under the root whatever home the run
	// had (#zxq3k08, Node's ruling on shape 4).
	toolsSpellings []string
	// ran is every program a process of the run executed, as the trace names it; opened every file a process of it read
	// the content of, which a case probe may ask about too (caseProbe).
	ran, opened map[string]bool
	// goCaches are goCache's spellings, as written and resolved, each without its leading slash (goCacheJoined).
	goCaches []string
	// cache is where the run wrote products, and caches is every spelling of every directory its lookups read them in:
	// the output directory and, when that is another, the build cache (location.ReadPlaces). cacheRoots is, for each
	// spelling, the directory it spells, as the journal names it.
	cacheRoots map[string]string
}

// inTree is name relative to the tree, when it is in it.
func (facts *traceFacts) inTree(name string) (string, bool) {
	for _, root := range facts.roots {
		if name == root {
			return ".", true
		}
		if under(name, root) {
			return strings.TrimPrefix(name, root+"/"), true
		}
	}
	return "", false
}

// cacheRoot is the directory spelling, one of caches, spells, as the journal names it: the run's cache when facts
// don't know it.
func (facts *traceFacts) cacheRoot(spelling string) string {
	if root, ok := facts.cacheRoots[spelling]; ok {
		return root
	}
	return facts.cache
}

func (facts *traceFacts) classify(name string, kinds int) []classed {
	if found, through := facts.throughLink(name, kinds); through {
		return found
	}
	return []classed{facts.classifyPath(name, kinds)}
}

// throughLink classes a path in the tree that passes through a symbolic link: the first link, read for where it
// points, and what the path resolves to, classed in its place (a target outside the tree is classed as what it is).
func (facts *traceFacts) throughLink(name string, kinds int) ([]classed, bool) {
	for _, root := range facts.roots {
		if !under(name, root) || name == root {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(name, root+"/"), "/")
		for index := range parts {
			relative := strings.Join(parts[:index+1], "/")
			info, statError := os.Lstat(filepath.Join(root, relative))
			if statError != nil {
				return nil, false
			}
			if info.Mode()&fs.ModeSymlink == 0 {
				continue
			}
			// A link inside a project's installed node_modules (npm's .bin) is the install's, which nodeInstallValue
			// values with each link by where it points; what it resolves to outside that node_modules is classed in its
			// place, as any read is (#4gp2ytz: adamic/language/api's .bin/tsc and .bin/tsserver refused the adapted
			// tree as untracked).
			if project, ok := facts.nodeInstallOf(relative); ok {
				found := []classed{{nodeInstallKind, project}}
				install := filepath.Join(root, filepath.FromSlash(project), "node_modules")
				if real := resolved(name); real != "" && !under(real, install) && !under(real, resolved(install)) {
					found = append(found, facts.classify(real, kinds)...)
				}
				return found, true
			}
			found := []classed{{"link", relative}}
			if !Tracked(facts.root, filepath.Join(facts.root, relative), false) {
				found = []classed{{refusal + "untracked", relative}}
			}
			if real := resolved(name); real != "" && real != name {
				found = append(found, facts.classify(real, kinds)...)
			}
			return found, true
		}
		return nil, false
	}
	return nil, false
}

// nodeInstallOf is the project whose installed node_modules relative is in, or is: the directory above relative's first
// node_modules, when git tracks that directory's package-lock.json and not its node_modules. Its first, never a nested
// one: node_modules/a/node_modules is the same install, made by the same npm ci.
func (facts *traceFacts) nodeInstallOf(relative string) (string, bool) {
	parts := strings.Split(relative, "/")
	index := slices.Index(parts, "node_modules")
	if index < 0 {
		return "", false
	}
	project := "."
	if index > 0 {
		project = strings.Join(parts[:index], "/")
	}
	directory := filepath.Join(facts.root, filepath.FromSlash(project))
	if Tracked(facts.root, filepath.Join(directory, "node_modules"), true) ||
		!Tracked(facts.root, filepath.Join(directory, "package-lock.json"), false) {
		return "", false
	}
	return project, true
}

func (facts *traceFacts) classifyPath(name string, kinds int) classed {
	if kinds == readAbsent && facts.caseProbe(name) {
		return classed{"filesystem", "case"}
	}
	looked := kinds&^(readStat|readAbsent) == 0
	for _, root := range facts.roots {
		if !under(name, root) {
			continue
		}
		relative := "."
		if name != root {
			relative = strings.TrimPrefix(name, root+"/")
		}
		if unkeyed(relative) || kinds == readAbsent && facts.goCacheJoined(relative) {
			return classed{}
		}
		if isGit(relative) {
			return classed{refusal + "git", relative}
		}
		if project, ok := facts.nodeInstallOf(relative); ok {
			return classed{nodeInstallKind, project}
		}
		// A write here never reaches a read set: any write into the tree refuses the whole run (Settle).
		// A path that was there when it was read (opened, listed or stat'ed: anything but a lookup that missed) must be
		// one the tree carries, whether or not it is still there: an installed node_modules is untracked, never absent.
		path := filepath.Join(facts.root, relative)
		if kinds&^readAbsent != 0 &&
			relative != "." &&
			!Tracked(facts.root, path, false) &&
			!Tracked(facts.root, path, true) {
			return classed{refusal + "untracked", relative}
		}
		switch {
		case kinds&(readContent|readExec) != 0:
			return classed{"content", relative}
		case kinds&readListing != 0:
			return classed{"listing", relative}
		}
		return classed{"exists", relative}
	}
	for _, cache := range facts.caches {
		if !under(name, cache) {
			continue
		}
		if name == cache {
			return classed{}
		}
		// A lookup in the cache that missed read nothing, as a miss in Go's build cache reads nothing: namedProduct
		// asking whether a product is pending under this trace, or one whose build never finished (Planner's step 5
		// tree on Home, Oct 11: three bridge-test-stage0 builds refused for "unknown product" at a pending path that
		// wasn't there).
		if kinds == readAbsent {
			return classed{}
		}
		parts := strings.Split(strings.TrimPrefix(name, cache+"/"), "/")
		switch {
		// Named under the directory it was read in as the journal names it, whichever spelling the trace used: the
		// output directory's or the build cache's, where the lookup that found it found it.
		case isKey(parts[0]):
			return classed{"product", filepath.Join(facts.cacheRoot(cache), parts[0])}
		case parts[0] == "pending" && len(parts) >= 3 && isKey(parts[2]):
			return classed{"product", filepath.Join(facts.cacheRoot(cache), "pending", parts[1], parts[2])}
		case parts[0] == "local" && len(parts) >= 2 && isKey(parts[1]):
			return classed{refusal + "local product", name}
		}
		return classed{}
	}
	// A path through another spelling of the tools root (the ~/.adamic-tools link) is the root's, read as if named
	// under it: a probe that missed can't be resolved through the link below, and the home it sits under is the run's,
	// so it keyed ~/.adamic-tools/... under ahra's home and /home/ahra/.adamic-tools/... absolute under a unit's (the
	// scoped pair on Golem, Oct 25: the wasm products' sysroot header probes, every set key moved with the home).
	// rooted is name as the tools root spells it, when name came through another spelling of the root.
	rooted := name
	for _, spelling := range facts.toolsSpellings {
		if under(name, spelling) {
			rooted = facts.tools + strings.TrimPrefix(name, spelling)
			break
		}
	}
	switch {
	case under(rooted, facts.trace) ||
		facts.executables[rooted] ||
		under(rooted, traceMarker[:len(traceMarker)-1]) ||
		slices.Contains(facts.buildLogs, rooted):
		return classed{}
	case under(rooted, facts.goRoot):
		return classed{"go", "release"}
	case under(rooted, facts.goCache), under(rooted, facts.goTelemetry), under(rooted, facts.nativeRuntimes):
		return classed{}
	case under(rooted, facts.goModules):
		return classed{"module", rooted}
	case under(rooted, facts.tools):
		relative := strings.TrimPrefix(strings.TrimPrefix(rooted, facts.tools), "/")
		if relative == "" {
			return classed{}
		}
		if kinds&readExec != 0 {
			return classed{"tool", relative}
		}
		return classed{"toolset", strings.Split(relative, "/")[0]}
	}
	if looked {
		// A lookup that only asks whether a path exists: a search along `PATH` (a location, never keyed: what is found
		// is keyed by its report), a path in a directory above the tree (node's node_modules search, realpath's lstat
		// of each parent), which every machine answers of its own tree, or a walk down to another known place.
		if facts.searched[filepath.Dir(rooted)] {
			return classed{}
		}
		aboveTree := slices.ContainsFunc(facts.roots, func(root string) bool { return under(root, rooted) })
		// A step of a walk down to a known place (realpath's lstat of each parent of the build cache) is the place's,
		// never keyed, unless it leads to the tree too, which above keys: where a run's cache sits isn't an input
		// (#n9jc61n, Planner's skip proof on Home, Oct 11: 12 products re-keyed between two runs of one tree, each
		// naming its own run's directory, ../trees-2 against ../trees-3).
		for _, place := range append(append([]string{
			facts.goRoot,
			facts.goCache,
			facts.goModules,
			facts.goTelemetry,
			facts.nativeRuntimes,
			facts.tools,
			facts.trace,
		}, facts.caches...), facts.temporary...) {
			if place != "" && under(place, rooted) && !aboveTree {
				return classed{}
			}
		}
		// A lookup that climbs to home or past it lands where every machine answers alike wherever its tree sits, so it
		// is keyed where it lands, below: home's, the machine's C stack (/lib, /usr) or an absolute path. Keyed
		// relative to the tree, ../../../../lib is /lib at Workshop's depth and a path under ~/loom-serve at a runner's
		// unit source, so every product whose build looked up the C stack missed on a runner (Builder's dry B2, Oct 12:
		// 29 of 39 product packages moved in the key check). The tree's own parents, and what sits between home and the
		// tree, stay relative.
		landed := !aboveTree && facts.landsWhereMachinesAgree(filepath.Dir(rooted))
		for _, root := range facts.roots {
			if under(root, filepath.Dir(rooted)) && !landed {
				// Ignored: both are absolute, one at or under the other's directory, which Rel always relates.
				relative, _ := filepath.Rel(root, rooted)
				return classed{"above", filepath.ToSlash(relative)}
			}
		}
		// A path beside one of the build cache's parents (node's node_modules and package.json search, walking up from
		// a product it runs) is keyed as above keys the tree's, relative to the cache: each run's cache sits elsewhere,
		// and what is beside it is the same.
		for _, cache := range facts.caches {
			if under(cache, filepath.Dir(rooted)) && !landed {
				// Ignored: both are absolute, one at or under the other's directory, which Rel always relates.
				relative, _ := filepath.Rel(cache, rooted)
				return classed{"above cache", filepath.ToSlash(relative)}
			}
		}
		// Deeper below a directory of the cache's chain that's under the home, the same: tsc's @types search, climbing
		// the parents of a product in a cache under the home, missed <the cache's parent>/node_modules/@types, which
		// named the tree's own directory, so two checkouts keyed the adapted tree apart (#4gp2ytz, Compiler's Golem
		// harness on 1412e316ed). Valued by whether it's there alone; a listing or a content read there is still the
		// home's, refused. Only a miss: a path that's there keeps its own class, system, home or any other, since a
		// test's temporary directories are its cache's siblings and on a runner they sit under the home, where this
		// rule took an lstat of the machine's usr/cc ahead of its system class (chg_gp66hxpv's red, Tests' read).
		for _, cache := range facts.caches {
			if kinds != readAbsent {
				break
			}
			for at := filepath.Dir(filepath.Dir(rooted)); at != "/" && at != "."; at = filepath.Dir(at) {
				if !under(cache, at) {
					continue
				}
				if at != facts.home && under(at, facts.home) {
					// Ignored: both are absolute, one at or under the other's directory, which Rel always relates.
					relative, _ := filepath.Rel(cache, rooted)
					return classed{"above cache", filepath.ToSlash(relative)}
				}
				break
			}
		}
	}
	// A directory on the build cache's own chain of parents, listed or opened to list (Go's os.Open of a directory has
	// no O_DIRECTORY, so it reads as content), is keyed as a lookup beside the cache's parents is: by its place
	// relative to the cache and whether it's there, never by the names it lists, so two boxes whose homes hold
	// different things settle to one key (#4gp2ytz: esbuild's resolver lists every parent of where it runs up to /,
	// looking for package.json, tsconfig.json and node_modules, and every product it bundled refused under a cache in
	// the home). Only that chain: a listing of any other directory under the home is still refused, and what the
	// resolver acts on, a file it opens or a directory it lists off the chain, is read as itself and refused there
	// (Tests' bounds, Builder's ruling).
	if rooted != "/" &&
		kinds&^(readStat|readAbsent|readListing|readContent) == 0 &&
		kinds&(readListing|readContent) != 0 &&
		isDirectory(rooted) {
		for _, cache := range facts.caches {
			if under(cache, rooted) && rooted != cache {
				// Ignored: both are absolute, one at or under the other's directory, which Rel always relates.
				relative, _ := filepath.Rel(cache, rooted)
				return classed{"above cache", filepath.ToSlash(relative)}
			}
		}
	}
	for _, place := range facts.kernel {
		if under(rooted, place) && !facts.deeperPlaceHolds(rooted, place) {
			return classed{}
		}
	}
	// The Windows GPU driver's libraries, WSL's mount (#6eexfyv): a build that opens one depends on its box's Windows
	// driver, which no key names, so it refuses; the loader's cache is valued without them for every other build.
	if under(rooted, wslLibraries) && kinds&(readContent|readExec) != 0 {
		return classed{refusal + "the Windows GPU driver", rooted}
	}
	// The machine's time zone (#cbw5jtf): /etc/localtime links to whatever zone the box was set to, which no key names
	// (Server's Los Angeles against the house's Denver, Oct 12: every product a traced Go oracle built missed on
	// Server). A unit's TZ=UTC reaches every tool (toolchain carries it), so a build that still reads it refuses; only
	// a look at it is keyed, as a system path. The zone database itself (/usr/share/zoneinfo) is tzdata's, valued by
	// its package.
	if slices.Contains(machineZone, rooted) && kinds&(readContent|readExec) != 0 {
		return classed{refusal + "the machine's time zone", rooted}
	}
	for _, place := range facts.system {
		if under(rooted, place) {
			// A machine directory a build only stat'd or opened to search in is keyed by whether and as what it exists,
			// never by its names: those are whatever the machine installed (Cloud's /usr/lib/x86_64-linux-gnu holds
			// `QEMU`'s 235 more), so a native product missed on every box but the one that built it (#vdha67a, measured
			// Oct 12). What the build found or missed in it is keyed path by path; a directory it listed stays keyed by
			// its names.
			if kinds&readListing == 0 && isDirectory(rooted) {
				return classed{"system directory", rooted}
			}
			return classed{"system", rooted}
		}
	}
	// A path that resolves through a symbolic link is what it resolves to (~/.adamic-tools, the link `PATH` runs clang
	// through, is ~/adamic-tools, the tools directory): its target is classed in its place, as strictly as if it had
	// been named. A machine file's link is keyed as itself (the system places, above), never resolved.
	if real := resolved(rooted); real != "" && real != rooted {
		return facts.classifyPath(real, kinds)
	}
	// Home and the temporary places nest either way, so a path is classed by the deepest of them that holds it, never
	// the first matched (Loom's ruling). A sealed image's home is /tmp/home, under a temporary place: matched first,
	// every home read was temp's, a content read refused as temp not made by this run rather than home's, and a lookup
	// kept as nothing, which no key then held. A keeper box's job tmpdir, ~/.cache/loom-keeper-tmp, is a temporary
	// place under home: what the job's tools leave there stays temp, never a ~/ entry. Of two places that both hold a
	// path one holds the other, so the longer is the deeper. A home that is itself a temporary place is home's (the
	// ruling's tie): a lookup there keeps its ~/ entry rather than nothing. With no home (UserHomeDir failed) home
	// holds nothing, and the temporary places class a path alone, as they always did (#e1wpvc7).
	deepest := -1
	for _, place := range facts.temporary {
		if length := len(strings.TrimSuffix(place, "/")); under(rooted, place) && length > deepest {
			deepest = length
		}
	}
	if deepest >= 0 && !(under(rooted, facts.home) && len(strings.TrimSuffix(facts.home, "/")) >= deepest) {
		// What the build's own processes made there never reaches here (record leaves it out). A directory opened
		// without O_DIRECTORY reads as content, but a directory has none (what it lists is getdents', its own read):
		// go's os.RemoveAll opens the temporary directory so to remove what the build made in it.
		if kinds&(readContent|readExec) != 0 && !isDirectory(rooted) {
			return classed{refusal + "temp not made by this run", rooted}
		}
		return classed{}
	}
	if rooted == "/" {
		return classed{}
	}
	if under(rooted, facts.home) {
		if looked {
			return classed{"home", "~/" + strings.TrimPrefix(strings.TrimPrefix(rooted, facts.home), "/")}
		}
		return classed{refusal + "home", rooted}
	}
	// A path anywhere else that was only looked for (a module resolver's virtual root, /adamic-prelude; clang's search
	// for a GCC installation, /opt/rh) is keyed by whether and as what it exists, the same on every machine that
	// answers alike; reading what one holds is still refused.
	if looked {
		return classed{"absolute", rooted}
	}
	return classed{refusal + "other", rooted}
}

// goCacheJoined says whether a path in the tree holds Go's build cache's own path below one of its directories: go list
// -test looks for the test main it cached at the package's directory joined to the cache's absolute path, a lookup
// that always misses (strace of go1.27.1 on Cloud, Oct 13: openat of <package>/home/ahra/.../gc/bb/...-d, `ENOENT`). It
// is go's bookkeeping in its own cache, never a tree path: classed as one, every product keyed where its builder's Go
// cache sat (#pqq9z5q: exists go/command/adamic/<`GOCACHE`>/28/...-d and go/compiler/bridge/typescript_go's, 313
// entries of Server's run).
func (facts *traceFacts) goCacheJoined(relative string) bool {
	for _, cache := range facts.goCaches {
		if strings.Contains("/"+relative+"/", "/"+cache+"/") {
			return true
		}
	}
	return false
}

// deeperPlaceHolds says whether a place the run classes on its own sits inside the kernel place and holds name too: a
// temporary place, the home, the user cache or a system place. A kernel place is the machine's runtime state, never an
// input, but a sealed job's scratch is under /run (/run/loom-scratch holds its `TMPDIR`, Go's work directory and the
// user cache, #7k79mkn), so a read there is the temporary place's or the home's, classed below as strictly as on a
// house box. Taken first, every such read was nothing: a content read of a temporary file no process of the run made
// settled unkeyed, where /tmp refuses it (#y70zzzw, J-8q1tavm on Pupa: eight build_cache tests whose fixtures sat under
// /run/loom-scratch/go-tmp), and content beside the runtime cache in a user cache under /run settled where ~/.cache
// refuses it. Only deeper places count, so /run itself, /run/user and the rest stay the kernel's.
func (facts *traceFacts) deeperPlaceHolds(name, kernel string) bool {
	for _, places := range [][]string{facts.temporary, {facts.home, facts.userCache}, facts.system} {
		for _, place := range places {
			if place != "" && place != kernel && under(place, kernel) && under(name, place) {
				return true
			}
		}
	}
	return false
}

// machine says whether name is in one of the system places, the machine's own files, keyed as themselves.
func (facts *traceFacts) machine(name string) bool {
	for _, place := range facts.system {
		if under(name, place) {
			return true
		}
	}
	return false
}

// landsWhereMachinesAgree says whether a directory a lookup looked in is the file system's root, the home directory or
// one of home's parents: what is there is the machine's, not the tree's place on it.
func (facts *traceFacts) landsWhereMachinesAgree(directory string) bool {
	return directory == "/" || directory == facts.home || under(facts.home, directory)
}

// caseProbe says whether a lookup that missed was a program asking whether the file system is case-sensitive:
// typescript-go's osvfs stats its own executable with every letter's case swapped as it starts (os.go's
// fileSystemCaseSensitivity), in every process that links it, and the answer is the machine's, not a path's.
// TypeScript's JavaScript sys asks the same of its own __filename, typescript.js, a file node read rather than ran
// (#4gp2ytz: adamic/language/api's, keyed as an absolute path naming the checkout, so the adapted tree keyed apart at
// two checkout paths). Only a swap of a program the run executed or a file it read is one; any other path in another
// case is the path it names.
func (facts *traceFacts) caseProbe(name string) bool {
	swapped := swapCase(name)
	return swapped != name && (facts.ran[swapped] || facts.executables[swapped] || facts.opened[swapped])
}
