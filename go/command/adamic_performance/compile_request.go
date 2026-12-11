package main

import "path/filepath"

// A compileRequest is where the compile half reads and writes: root is the repository's, which every source path is
// read from, and work the temporary directory, which holds hello.a, every output, every build log and both caches.
type compileRequest struct {
	root   string
	work   string
	rounds int
}

// cacheSettings put both of the build's caches in work, so the cold build is cold and nothing reaches this machine's.
func (request compileRequest) cacheSettings() []string {
	return []string{
		"XDG_CACHE_HOME=" + filepath.Join(request.work, "cache"),
		"ADAMIC_BUILD_CACHE_DIR=" + filepath.Join(request.work, "build-cache"),
	}
}

// output is where a program's build writes its binary, the same path every round.
func (request compileRequest) output(name string) string {
	return filepath.Join(request.work, "out", name)
}
