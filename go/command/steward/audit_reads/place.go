package audit_reads

import (
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A Place is where a read path lies, as the audit classes it. Only a tracked file is held to a unit's key, the tree's
// or one a submodule tracks at the commit its gitlink pins, since a key holds a submodule's files by path as it holds
// the tree's; every other place is counted apart and never reported, since no key of the tree's names it: what the go
// command and the system read for a build, what a test makes for itself, a file a submodule doesn't track, and git's
// own files.
type Place string

const (
	// PlaceTree is a file the tree tracks, or one of its submodules does, or a directory holding one, which a unit's
	// key must hold.
	PlaceTree Place = "tree"
	// PlaceUntracked is a path in the tree that it doesn't track as a file, nor holds one beneath: a build's output, a
	// file or a directory a test made.
	PlaceUntracked Place = "untracked"
	// PlaceSubmodule is a path inside one of the tree's submodules that the submodule doesn't track as a file at its
	// commit: a directory, or what a build or a test left there, which no key can name.
	PlaceSubmodule Place = "submodule"
	// PlaceGit is git's own, a .git in the tree (build_cache.IsGit), which no key can name.
	PlaceGit Place = "git"
	// PlaceModuleCache is go's module cache, its modules held by the key's module entries.
	PlaceModuleCache Place = "module cache"
	// PlaceGo is a Go toolchain's own files, its sources, tools and binaries, held by the key's tools.
	PlaceGo Place = "go"
	// PlaceTemporary is a temporary place, a test's or a build's scratch.
	PlaceTemporary Place = "temporary"
	// PlaceKernel is the kernel's own state: /proc, /sys, /dev and /run.
	PlaceKernel Place = "kernel"
	// PlaceSystem is the machine's own files: its libraries, programs and configuration, held by the image.
	PlaceSystem Place = "system"
	// PlaceOther is any other path.
	PlaceOther Place = "other"
)

// Places are every place but the tree's, in the order a count line says them.
var Places = []Place{
	PlaceUntracked,
	PlaceSubmodule,
	PlaceGit,
	PlaceModuleCache,
	PlaceGo,
	PlaceTemporary,
	PlaceKernel,
	PlaceSystem,
	PlaceOther,
}

// temporaryPlaces are the temporary places, a sealed job's scratch among them (/run/loom-scratch, where its `TMPDIR`
// and go's work directory sit).
var temporaryPlaces = []string{"/tmp", "/var/tmp", "/dev/shm", "/run/loom-scratch"}

// kernelPlaces are where the kernel shows its own state.
var kernelPlaces = []string{"/proc", "/sys", "/dev", "/run"}

// systemPlaces are the machine's own files.
var systemPlaces = []string{"/usr", "/lib", "/lib32", "/lib64", "/bin", "/sbin", "/etc", "/opt", "/var"}

// A placed path is where a path lies: its place, its path from the tree's root when it is in the tree, the gitlink of
// the submodule it lies in, when it lies in one, and whether it is a directory of the tree, one holding a tracked file.
type placed struct {
	place     Place
	relative  string
	gitlink   string
	directory bool
}

// placeOf is where name, an absolute path, lies, root being the tree's root in the trace. A path in the tree is classed
// first, by root alone, so no rule for the places outside it can take a tree file away from its unit's key.
func placeOf(name, root string, keys Keys) placed {
	if relative, inside := within(name, root); inside {
		gitlink, inSubmodule := keys.Gitlink(relative)
		switch {
		case build_cache.IsGit(relative):
			return placed{place: PlaceGit, relative: relative}
		case keys.Tracked(relative):
			return placed{place: PlaceTree, relative: relative, gitlink: gitlink}
		case keys.Directory(relative):
			return placed{place: PlaceTree, relative: relative, gitlink: gitlink, directory: true}
		case inSubmodule:
			return placed{place: PlaceSubmodule, relative: relative, gitlink: gitlink}
		}
		return placed{place: PlaceUntracked, relative: relative}
	}
	segments := strings.Split(strings.TrimPrefix(name, "/"), "/")
	switch {
	case moduleCache(segments):
		return placed{place: PlaceModuleCache}
	case goToolchain(segments):
		return placed{place: PlaceGo}
	case underAny(name, temporaryPlaces):
		return placed{place: PlaceTemporary}
	case underAny(name, kernelPlaces):
		return placed{place: PlaceKernel}
	case underAny(name, systemPlaces):
		return placed{place: PlaceSystem}
	}
	return placed{place: PlaceOther}
}

// gitlinkOf is the gitlink of gitlinks that relative is, or lies under, and whether there is one.
func gitlinkOf(gitlinks []string, relative string) (string, bool) {
	index := slices.IndexFunc(gitlinks, func(gitlink string) bool {
		return relative == gitlink || strings.HasPrefix(relative, gitlink+"/")
	})
	if index < 0 {
		return "", false
	}
	return gitlinks[index], true
}

// within is name's path from root, and whether name is root or lies under it.
func within(name, root string) (string, bool) {
	if name == root {
		return ".", true
	}
	relative, inside := strings.CutPrefix(name, root+"/")
	return relative, inside && relative != ""
}

// underAny says name is one of places or lies under one.
func underAny(name string, places []string) bool {
	return slices.ContainsFunc(places, func(place string) bool {
		return name == place || strings.HasPrefix(name, place+"/")
	})
}

// moduleCache says a path's segments run through go's module cache, `<GOPATH>/pkg/mod`, wherever `GOMODCACHE` sits: a
// toolchain go downloads lives there too, as a module.
func moduleCache(segments []string) bool {
	for index := 0; index+1 < len(segments); index++ {
		if segments[index] == "pkg" && segments[index+1] == "mod" {
			return true
		}
	}
	return false
}

// goToolchain says a path's segments run through a Go toolchain's root, a directory named go, go1.<minor>... or
// go-1.<minor>, into its src, pkg, bin, lib or misc: /usr/local/go/src/fmt, /usr/lib/go-1.22/bin/go.
func goToolchain(segments []string) bool {
	for index := 0; index+1 < len(segments); index++ {
		root := segments[index]
		named := root == "go" || strings.HasPrefix(root, "go1.") || strings.HasPrefix(root, "go-1.")
		if named && slices.Contains([]string{"src", "pkg", "bin", "lib", "misc"}, segments[index+1]) {
			return true
		}
	}
	return false
}
