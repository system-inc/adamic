package build_cache

import (
	"bufio"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// packageIndex is one dpkg database read: owners (each file's package, read only by Settle) and versions (each
// package's, read by every lookup), each once.
type packageIndex struct {
	ownersOnce, versionsOnce sync.Once
	owners, versions         map[string]string
	// conffiles are configuration files' md5s from status; sums are each package's md5sums, read when first asked.
	conffiles map[string]string
	sums      sync.Map
}

func (index *packageIndex) owner(path string) (string, bool) {
	index.ownersOnce.Do(func() {
		index.owners = map[string]string{}
		lists, globError := filepath.Glob(filepath.Join(dpkgDirectory, "info", "*.list"))
		if globError != nil {
			// A database whose path makes no pattern lists no package, so every file is valued by its content.
			return
		}
		sort.Strings(lists)
		for _, list := range lists {
			name := strings.TrimSuffix(filepath.Base(list), ".list")
			file, openPackageFileError := openPackageFile(list)
			if openPackageFileError != nil {
				continue
			}
			var paths []string
			scanner := bufio.NewScanner(file)
			for scanner.Scan() {
				paths = append(paths, scanner.Text())
			}
			// Ignored: the list is opened only to read, and every line it gave is read by now.
			file.Close()
			// A list that didn't read whole is set aside, as one that doesn't open is: its files are valued by content.
			if scanner.Err() != nil {
				continue
			}
			for _, listed := range paths {
				index.owners[listed] = name
			}
		}
	})
	owner, ok := index.owners[path]
	return owner, ok
}

func (index *packageIndex) version(name string) (string, bool) {
	index.versionsOnce.Do(func() {
		index.versions, index.conffiles = map[string]string{}, map[string]string{}
		file, openPackageFileError := openPackageFile(filepath.Join(dpkgDirectory, "status"))
		if openPackageFileError != nil {
			return
		}
		// Ignored: the status file is opened only to read, and is read whole before this returns.
		defer file.Close()
		var name string
		var architecture string
		var version string
		flush := func() {
			if name != "" && version != "" {
				index.versions[name] = version
				index.versions[name+":"+architecture] = version
			}
			name, architecture, version = "", "", ""
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 1<<20), 1<<24)
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				flush()
			case strings.HasPrefix(line, "Package: "):
				name = strings.TrimPrefix(line, "Package: ")
			case strings.HasPrefix(line, "Architecture: "):
				architecture = strings.TrimPrefix(line, "Architecture: ")
			case strings.HasPrefix(line, "Version: "):
				version = strings.TrimPrefix(line, "Version: ")
			case strings.HasPrefix(line, " /"):
				// A Conffiles line: " /etc/path md5".
				if fields := strings.Fields(line); len(fields) >= 2 {
					index.conffiles[fields[0]] = fields[1]
				}
			}
		}
		if scanner.Err() != nil {
			// A status that didn't read whole is set aside, as one that doesn't open is: it vouches for no version and
			// no conffile.
			index.versions, index.conffiles = map[string]string{}, map[string]string{}
			return
		}
		flush()
	})
	version, ok := index.versions[name]
	return version, ok
}

// installed is the md5 dpkg recorded for a file it installed: from the package's md5sums, or its conffile hash.
func (index *packageIndex) installed(owner, path string) string {
	index.version("")
	if sum, ok := index.conffiles[path]; ok {
		return sum
	}
	found, ok := index.sums.Load(owner)
	if !ok {
		sums := map[string]string{}
		if file, openPackageFileError := openPackageFile(
			filepath.Join(dpkgDirectory, "info", owner+".md5sums"),
		); openPackageFileError == nil {
			content, readError := io.ReadAll(file)
			// Ignored: the md5sums file is opened only to read, and is read whole by now.
			file.Close()
			// md5sums that didn't read whole are set aside, as ones that don't open are: they vouch for no file.
			if readError == nil {
				for _, line := range strings.Split(string(content), "\n") {
					// "<md5>  <path without its leading slash>"
					if sum, name, ok := strings.Cut(line, "  "); ok {
						sums["/"+name] = sum
					}
				}
			}
		}
		found, _ = index.sums.LoadOrStore(owner, sums)
	}
	sums, isSums := found.(map[string]string)
	if !isSums {
		// Invariant: installed is index.sums' only writer, and it stores a map of path to md5.
		panic(fmt.Sprintf("the md5sums held for %s are a %T", owner, found))
	}
	return sums[path]
}
