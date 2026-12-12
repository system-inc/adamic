package main

import (
	"path/filepath"
	"time"
)

// A gameRequest is what -game was asked.
type gameRequest struct {
	goBinary string // the go that builds the Go entries, as an absolute path
	rustc    string // the rustc that builds the Rust entries, as an absolute path
	crates   string // the directory of rlibs the Rust entries link against, as an absolute path
	// pcre is the prefix libpcre and libpcre2 are unpacked under (dpkg -x), as an absolute path, or
	// empty, when the regexredux entries build and run against the system's.
	pcre string
	// goModules is a module cache holding every module the Go entries import, as an absolute path, which
	// their builds read offline, or empty, when they use -go's own cache and proxy.
	goModules string
	samples   int
	only      string
	timeout   time.Duration
	seed      uint64 // ADAMIC_BENCH_PAD's lengths are drawn from it
}

// pcreLibraries is the directory -pcre's libraries sit in, as dpkg -x unpacks them, or empty with no
// -pcre.
func (request gameRequest) pcreLibraries() string {
	if request.pcre == "" {
		return ""
	}
	return filepath.Join(request.pcre, "usr", "lib", "x86_64-linux-gnu")
}

// pcreBuild is what a Go build of an entry that links `PCRE` adds to its environment: pkg-config reads
// -pcre's pkgconfig directory in place of its default search (PKG_CONFIG_LIBDIR, so no host .pc file is
// ever read), with -pcre as its sysroot, since the .pc files dpkg -x unpacks still say /usr; and cgo's
// compiler and linker look in its headers and libraries outright too. cgo's own -O2 -g stay, which
// setting CGO_CFLAGS or CGO_LDFLAGS would otherwise drop. The pkg-config on `PATH` is the caller's (J-q175xd8
// found Golem had none). Nothing without -pcre.
func (request gameRequest) pcreBuild() []string {
	if request.pcre == "" {
		return nil
	}
	return []string{
		"PKG_CONFIG_LIBDIR=" + filepath.Join(request.pcreLibraries(), "pkgconfig"),
		"PKG_CONFIG_SYSROOT_DIR=" + request.pcre,
		"CGO_CFLAGS=-O2 -g -I" + filepath.Join(request.pcre, "usr", "include"),
		"CGO_LDFLAGS=-O2 -g -L" + request.pcreLibraries(),
	}
}

// goModulesBuild is what a Go entry's build adds to its environment with -go-modules: that cache, read
// with the proxy off, so the build fetches nothing and writes no module. Bench's own build of adamic keeps
// the process's cache: a sealed job's is the image's, read-only, where go-pcre isn't (J-deptcta). Nothing
// without -go-modules.
func (request gameRequest) goModulesBuild() []string {
	if request.goModules == "" {
		return nil
	}
	return []string{"GOMODCACHE=" + request.goModules, "GOPROXY=off", "GOSUMDB=off"}
}

// pcreRun is what every run of an entry that links `PCRE` adds to its environment, so the dynamic
// loader finds -pcre's libraries: LD_LIBRARY_PATH, chosen over an rpath so each binary is linked as
// the game linked it. Nothing without -pcre.
func (request gameRequest) pcreRun() []string {
	if request.pcre == "" {
		return nil
	}
	return []string{"LD_LIBRARY_PATH=" + request.pcreLibraries()}
}
