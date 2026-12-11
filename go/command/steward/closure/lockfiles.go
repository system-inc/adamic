package closure

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
)

// A Lockfile is one npm project's package-lock.json, hashed, with every package it resolves.
type Lockfile struct {
	HashedFile
	LockfileVersion int             `json:"lockfileVersion"`
	Packages        []LockedPackage `json:"packages"`
}

// A LockedPackage is one entry of a lockfile's packages: where npm installs it, the package, and the tarball and
// integrity an install fetches it by. A link, a workspace's own package, has no tarball.
type LockedPackage struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Resolved  string `json:"resolved,omitempty"`
	Integrity string `json:"integrity,omitempty"`
	Link      bool   `json:"link,omitempty"`
}

// lockfileName is the name npm writes its lockfile under.
const lockfileName = "package-lock.json"

// lockfileRead is the part of a package-lock.json the listing reads. A version 1 lockfile has no packages object,
// only dependencies, and is refused: npm has written version 2 or 3 since npm 7.
type lockfileRead struct {
	LockfileVersion int `json:"lockfileVersion"`
	Packages        map[string]struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		Resolved  string `json:"resolved"`
		Integrity string `json:"integrity"`
		Link      bool   `json:"link"`
	} `json:"packages"`
}

// readLockfiles is every npm lockfile the tree at top tracks, whose index entries are entries, sorted by path. A
// lockfile counts when it is named package-lock.json with a tracked package.json beside it and lies under no
// node_modules, the rule go/progress/block_report/environment.sh caches the box's npm installs by: a test's fixture
// that only looks like one (an audit lock of `[1,2]` with no package.json beside it) is no install. Each is read from
// the tree's own files.
func readLockfiles(top string, entries []indexEntry) ([]Lockfile, error) {
	tracked := map[string]bool{}
	for _, entry := range entries {
		tracked[entry.Path] = true
	}
	lockfiles := []Lockfile{}
	for _, entry := range entries {
		if path.Base(entry.Path) != lockfileName || entry.Mode == gitlinkMode {
			continue
		}
		if slices.Contains(strings.Split(entry.Path, "/"), "node_modules") {
			continue
		}
		if !tracked[path.Join(path.Dir(entry.Path), "package.json")] {
			continue
		}
		hashed, contents, hashError := hashedFile(top, entry.Path)
		if hashError != nil {
			return nil, hashError
		}
		var read lockfileRead
		if decodeError := json.Unmarshal(contents, &read); decodeError != nil {
			return nil, fmt.Errorf("%s: %w", entry.Path, decodeError)
		}
		if read.LockfileVersion < 2 || read.Packages == nil {
			return nil, fmt.Errorf("%s is lockfile version %d with no packages object, and npm 7 on writes 2 or 3",
				entry.Path, read.LockfileVersion)
		}
		lockfile := Lockfile{HashedFile: hashed, LockfileVersion: read.LockfileVersion, Packages: []LockedPackage{}}
		for key, value := range read.Packages {
			// The empty key is the project itself, which the lockfile describes and no install fetches.
			if key == "" {
				continue
			}
			name := value.Name
			if name == "" {
				// npm leaves the name out where the path says it: the part after the last node_modules/.
				name = key
				if index := strings.LastIndex(key, "node_modules/"); index >= 0 {
					name = key[index+len("node_modules/"):]
				}
			}
			lockfile.Packages = append(lockfile.Packages, LockedPackage{Path: key, Name: name, Version: value.Version,
				Resolved: value.Resolved, Integrity: value.Integrity, Link: value.Link})
		}
		slices.SortFunc(lockfile.Packages, func(first LockedPackage, second LockedPackage) int {
			return strings.Compare(first.Path, second.Path)
		})
		lockfiles = append(lockfiles, lockfile)
	}
	slices.SortFunc(lockfiles, func(first Lockfile, second Lockfile) int {
		return strings.Compare(first.Path, second.Path)
	})
	return lockfiles, nil
}
