package native_runtime

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/system-inc/adamic/internal/buildcache/location"
	"github.com/system-inc/adamic/internal/toolchain"
)

// A RuntimeFile is one of the runtime's files a compile reads, by its name and what it holds: the embedded runtime's
// (ReadRuntime), and the headers internal/native's split and tsgo builds compile beside it.
type RuntimeFile struct {
	Name     string
	Contents []byte
}

// runtimeBuilds serializes builders of the same disk entry within this process. Different flag
// sets can build concurrently. Across processes, a lock beside the entry has one of them build it (lockRuntime), and
// only a complete directory is published by rename.
var runtimeBuilds sync.Map

// RuntimeLibrary returns a cached static library compiled with Flags(options). An empty directory
// uses the embedded runtime; the fuzzer supplies another checkout's runtime directory instead.
// Sources and headers are snapshotted together, so the key and the compiled bytes cannot disagree.
func RuntimeLibrary(directory string, options Options) (string, error) {
	return runtimeLibrary(directory, options, nil)
}

// RuntimeLibraryForSource is RuntimeLibrary for a program's emitted C, its archive compiled with the runtime features
// that C turns on (FeatureFlags).
func RuntimeLibraryForSource(directory string, source string, options Options) (string, error) {
	return runtimeLibrary(directory, options, FeatureFlags(source))
}

// A RuntimeRequest is one archive of the embedded runtime a build links, as a supplier (SupplyRuntimes) is asked for
// it. Parts are everything its key reads, as runtimeKey hashes them (runtimeKeyParts), spelled as this machine reaches
// them. Portable are the same parts as every machine spells them, for a key that travels: Compiler and Archiver are
// left for the caller to key by what they report, and every path inside the compiler's installation is named from
// it, so a runner reaching clang through $ADAMIC_TOOLS/bin keys as Workshop does through ~/.adamic-tools/bin
// (#94aa17s's class: typeaware's native keyed apart on the two). Features and Options are what asked for it, Options
// with its target resolved (ResolveTarget), so a request never reads "" for the triple its flags name, and with no
// Notes, which is nothing of the archive. Files and Flags are what Build compiles, the runtime's files and every flag,
// which Parts and Portable hold.
type RuntimeRequest struct {
	Parts    []string
	Portable []string
	Compiler string
	Archiver string
	Features []string
	Options  Options
	Files    []RuntimeFile
	Flags    []string
}

// Build compiles the archive into directory as the runtime cache holds one, runtime.a beside the runtime's files,
// compiling up to workers of its translation units at once: one where a test waits on it, as the cache compiles, and
// more where a product build is given the CPUs for it. Each compile holds a token of jobserver, the one it's handed and
// never the process's, and a nil one bounds none (#yzwm4rj): so the archive's build reads no state that reaches its
// bytes from outside its own initializers, and its key, which the jobserver never enters, is all its bytes depend on.
// The one outside value it reads is $ADAMIC_BUILD_LOG, which only names where its timing lines go (BuildLog).
func (request RuntimeRequest) Build(directory string, workers int, jobserver *Jobserver) error {
	return CompileRuntime(
		request.Files,
		request.Flags,
		request.Compiler,
		directory,
		workers,
		jobserver,
		PartsKey(request.Parts),
	)
}

// runtimeSupplier, when set, supplies every archive of the embedded runtime this process links, in place of the
// runtime cache (SupplyRuntimes).
var runtimeSupplier atomic.Pointer[func(RuntimeRequest) (string, error)]

// suppliedRuntimes holds what the supplier gave for each key, asked once per process, as the cache is.
var suppliedRuntimes sync.Map

type suppliedRuntime struct {
	once        sync.Once
	library     string
	supplyError error
}

// SupplyRuntimes has supplier provide every archive of the embedded runtime this process links, instead of the runtime
// cache: it returns the directory holding the request's archive, which it may fill with the request's Build, or the
// error a build linking it fails with. It is asked once per key in a process. Another checkout's runtime
// (RuntimeLibrary's directory) and split tsgo's still come from the cache. internal/oracle's tests supply each from a
// buildcache product, which a runner reads and never builds (#sqmn7jk: lap 3's red was these archives compiled inside
// the first test to need one, 27 s alone where the program takes 5).
func SupplyRuntimes(supplier func(RuntimeRequest) (string, error)) {
	stored := supplier
	runtimeSupplier.Store(&stored)
}

// runtimeFeatures are the runtime's features a program's C turns on with a leading #define (cProgram), in the order
// their -D flags are given.
var runtimeFeatures = []string{
	"ADAMIC_CLOSURE_CONVENTION",
	"ADAMIC_CANONICAL_CLOSURES",
	"ADAMIC_CLOSURE_RECEIVERS",
	"ADAMIC_REGEXP_REPLACE_CALLBACK",
	"ADAMIC_NODE_HOST",
	"ADAMIC_CLOSURE_DISCARDS",
}

// RuntimeRequestFor is the request a build of a program with these features (as Features names them) and options
// makes of the supplier, for a product to build ahead.
func RuntimeRequestFor(options Options, features ...string) (RuntimeRequest, error) {
	var source strings.Builder
	for _, feature := range features {
		if !slicesContain(runtimeFeatures, feature) {
			return RuntimeRequest{}, fmt.Errorf("native: no runtime feature %s", feature)
		}
		fmt.Fprintf(&source, "#define %s 1\n", feature)
	}
	files, flags, compiler, version, runtimeInputsError := RuntimeInputs("", options, FeatureFlags(source.String()))
	if runtimeInputsError != nil {
		return RuntimeRequest{}, runtimeInputsError
	}
	return RuntimeRequestOf(files, flags, compiler, version, options)
}

// RuntimeFeatures are every runtime feature a program's C can turn on, in their order, a copy of runtimeFeatures, for a
// build that compiles the runtime with all of them (internal/native's GCC audit).
func RuntimeFeatures() []string {
	return slices.Clone(runtimeFeatures)
}

// Features are the runtime features a program's C turns on, in runtimeFeatures' order.
func Features(source string) []string {
	var features []string
	for _, feature := range runtimeFeatures {
		if strings.Contains(source, "#define "+feature+" 1\n") {
			features = append(features, feature)
		}
	}
	return features
}

// SourceFlags are the compiler flags matching the runtime features in emitted C, which compile anything built for one
// program's emitted C: its runtime library, a split unit (internal/native's), the checker-archive build. It is the one
// home for those flags, so a new build path that starts from Flags(options) alone meets adamic.h's layouts without the
// program's features.
func SourceFlags(source string, options Options) []string {
	return append(Flags(options), FeatureFlags(source)...)
}

// FeatureFlags are the runtime features emitted C turns on with its leading #defines, as -D flags,
// so every unit compiled with that C (the runtime's own .c files, and a header included before
// those #defines) sees the same layouts.
func FeatureFlags(source string) []string {
	var flags []string
	for _, feature := range Features(source) {
		flags = append(flags, "-D"+feature+"=1")
	}
	return flags
}

func runtimeLibrary(directory string, options Options, extraFlags []string) (string, error) {
	files, flags, compiler, version, runtimeInputsError := RuntimeInputs(directory, options, extraFlags)
	if runtimeInputsError != nil {
		return "", runtimeInputsError
	}
	return RuntimeLibraryFromInputs(files, flags, compiler, version, options, directory == "", "native-runtime")
}

// RuntimeLibraryFromInputs is the archive these inputs compile (RuntimeInputs'): the supplier's, when one is set
// (SupplyRuntimes) and supplied says the files are the embedded runtime's, or else the one the native cache named
// namespace holds, built there on a miss (CachedRuntime), whose notes go to options' (NotesWriter). internal/native's
// regexp compiler archive takes it with a namespace of its own.
func RuntimeLibraryFromInputs(
	files []RuntimeFile,
	flags []string,
	compiler, version string,
	options Options,
	supplied bool,
	namespace string,
) (string, error) {
	if supplier := runtimeSupplier.Load(); supplier != nil && supplied {
		request, runtimeRequestOfError := RuntimeRequestOf(files, flags, compiler, version, options)
		if runtimeRequestOfError != nil {
			return "", runtimeRequestOfError
		}
		value, _ := suppliedRuntimes.LoadOrStore(PartsKey(request.Parts), &suppliedRuntime{})
		supplied, isSupplied := value.(*suppliedRuntime)
		if !isSupplied {
			// Invariant: suppliedRuntimes is this file's, and the LoadOrStore above is the one place it is stored to,
			// always with a *suppliedRuntime.
			panic(fmt.Sprintf("native: suppliedRuntimes holds a %T", value))
		}
		supplied.once.Do(func() {
			held, supplierError := (*supplier)(request)
			if supplierError != nil {
				supplied.supplyError = supplierError
				return
			}
			supplied.library = filepath.Join(held, "runtime.a")
			if info, statError := os.Stat(supplied.library); statError != nil || !info.Mode().IsRegular() {
				supplied.supplyError = fmt.Errorf("native: the supplied runtime %s holds no runtime.a", held)
			}
		})
		return supplied.library, supplied.supplyError
	}
	cache, cacheDirectoryError := CacheDirectory(namespace)
	if cacheDirectoryError != nil {
		return "", cacheDirectoryError
	}
	return CachedRuntime(files, flags, compiler, version, cache, options.NotesWriter())
}

// RuntimeInputs are what a runtime archive is compiled from: the runtime's files (directory's, or the embedded
// runtime's when it is empty, without the units of features the flags leave off), the flags, and the compiler with its
// version.
func RuntimeInputs(
	directory string,
	options Options,
	extraFlags []string,
) ([]RuntimeFile, []string, string, string, error) {
	if validateOptionsError := ValidateOptions(options); validateOptionsError != nil {
		return nil, nil, "", "", validateOptionsError
	}
	var sources fs.FS = Sources
	root := "c"
	if directory != "" {
		sources, root = os.DirFS(directory), "."
	}
	files, readRuntimeError := ReadRuntime(sources, root)
	if readRuntimeError != nil {
		return nil, nil, "", "", fmt.Errorf("native: runtime: %w", readRuntimeError)
	}
	if !slicesContain(extraFlags, "-DADAMIC_REGEXP_REPLACE_CALLBACK=1") {
		kept := files[:0]
		for _, file := range files {
			if file.Name != "regexp_replace.c" {
				kept = append(kept, file)
			}
		}
		files = kept
	}
	if !slicesContain(extraFlags, "-DADAMIC_NODE_HOST=1") {
		kept := files[:0]
		for _, file := range files {
			if file.Name != "node_host.c" {
				kept = append(kept, file)
			}
		}
		files = kept
	}
	// Compiler harnesses compile these files directly. Ordinary archives need
	// neither their empty translation units nor the large compiler-only tables.
	if !slicesContain(extraFlags, "-DADAMIC_REGEXP_RUNTIME_COMPILER=1") {
		kept := files[:0]
		for _, file := range files {
			if !strings.HasPrefix(file.Name, "regexp_compile") {
				kept = append(kept, file)
			}
		}
		files = kept
	}
	// The program toolchain resolves is the one the key names and every step of the build runs.
	compiler, pathError := toolchain.Path(CompilerName(options))
	if pathError != nil {
		return nil, nil, "", "", fmt.Errorf("native: %w", pathError)
	}
	// Its version is read under the build's triple, which picks clang's config files (#5xsd2ha), as every compile
	// passes it.
	resolved, resolveTargetError := ResolveTarget(options)
	if resolveTargetError != nil {
		return nil, nil, "", "", resolveTargetError
	}
	version, combinedOutputError := toolchain.Command(
		compiler,
		"--target="+resolved.Target,
		"--version",
	).CombinedOutput()
	if combinedOutputError != nil {
		return nil, nil, "", "", fmt.Errorf("native: clang --version: %w\n%s", combinedOutputError, version)
	}
	return files, append(Flags(options), extraFlags...), compiler, string(version), nil
}

// CacheDirectory is where a native cache named name is written: under the build cache, or the output directory of a
// process that only reads the cache (location.Output), never under this machine's home on native's own account, so a
// sandboxed build that names its cache writes nothing under `HOME`. An entry is looked for there first, then at the
// same place under the build cache (location.ReadPlaces).
func CacheDirectory(name string) (string, error) {
	cache, outputError := location.Output()
	if outputError != nil {
		return "", fmt.Errorf("native: cache directory: %w", outputError)
	}
	return filepath.Join(cache, name), nil
}

// CachedFile is the first place file, under a native cache's entry where this process writes it, is a regular file at:
// there, then at the same place under the build cache (location.ReadPlaces).
func CachedFile(file string) (string, bool) {
	for _, place := range location.ReadPlaces(file) {
		if info, statError := os.Stat(place); statError == nil && info.Mode().IsRegular() {
			return place, true
		}
	}
	return "", false
}

// ReadRuntime is every .c and .h file directly under root in sources, in the order fs.ReadDir lists them: Sources at
// "c" for the embedded runtime, or another checkout's runtime directory.
func ReadRuntime(sources fs.FS, root string) ([]RuntimeFile, error) {
	entries, readDirectoryError := fs.ReadDir(sources, root)
	if readDirectoryError != nil {
		return nil, readDirectoryError
	}
	var files []RuntimeFile
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".c") && !strings.HasSuffix(entry.Name(), ".h")) {
			continue
		}
		contents, readFileError := fs.ReadFile(sources, path.Join(root, entry.Name()))
		if readFileError != nil {
			return nil, readFileError
		}
		files = append(files, RuntimeFile{entry.Name(), contents})
	}
	return files, nil
}

// RuntimeSourceDigest is the sha256 of every file of the embedded runtime, named and by what it holds, every feature's
// units included: the runtime as its sources say it, with nothing of the machine or the compiler that builds it, so it
// is the same on every machine. internal/oracle's counts table keys each row by it (countDigest).
func RuntimeSourceDigest() (string, error) {
	files, readRuntimeError := ReadRuntime(Sources, "c")
	if readRuntimeError != nil {
		return "", fmt.Errorf("native: runtime: %w", readRuntimeError)
	}
	parts := []string{"adamic-runtime-sources-v1"}
	for _, file := range files {
		parts = append(parts, fmt.Sprintf("file %s %x", file.Name, sha256.Sum256(file.Contents)))
	}
	return PartsKey(parts), nil
}

// runtimeKey addresses a compiled runtime by everything its compile reads (runtimeKeyParts).
func runtimeKey(files []RuntimeFile, flags []string, compiler string, version string, headers string) string {
	return PartsKey(runtimeKeyParts(files, flags, compiler, version, headers))
}

// runtimeKeyParts is everything a compiled runtime's compile reads: the platform, the compiler and its version, the
// archiver beside it, and its sources (runtimeSourceParts): the system headers the compile reads (HeadersRead), so a
// runtime compiled against other C library or compiler headers is never taken for this one, the flags, and the
// runtime's files by what they hold. A supplied runtime's product is keyed by the same parts as every machine spells
// them (PortableKeyParts), so the two keys can't move apart.
func runtimeKeyParts(files []RuntimeFile, flags []string, compiler string, version string, headers string) []string {
	parts := append(
		runtimePlatformParts(),
		"compiler "+compiler,
		"version "+version,
		"archiver "+ArchiverName(compiler),
	)
	return append(parts, runtimeSourceParts(files, flags, headers)...)
}

// runtimePlatformParts open every runtime key: its version and the platform it is compiled for.
func runtimePlatformParts() []string {
	// v2: objects no longer carry the build directory (-ffile-prefix-map), so a v1 archive built without it is never
	// reused. v3: the map covers the directory's resolved spelling too, so a v2 archive a Mac built under /private/var
	// isn't reused. v4: the archive's members carry no time (ZERO_AR_DATE), so a v3 archive Apple's ar stamped isn't
	// reused. v5: clang and ar run under toolchain.Env, not the caller's environment, so a v4 archive built under
	// whatever the caller had set (`CPATH`, `SDKROOT`, CCC_OVERRIDE_OPTIONS) isn't reused.
	// v6: the key is a list of named parts, each file by the sha256 of what it holds, so a product can be keyed by
	// them. v7: objects no longer carry where the compiler is installed or the sysroot sits (ClangIn), so a v6 archive
	// whose debug info named either is never reused (#8wgk65j).
	// v8: the ir-tags part leaves, since adamic.h's enum adamic_ir_type is one of the hashed files and
	// internal/native's TestIRTypeTags holds it equal to ir.TypeTags, so the key holds the tags through adamic.h's
	// bytes, and the runtime's package imports no compiler package (#tb722h2).
	// The platform is the build's (BuildPlatform), not this process's, so an arm64 archive cross-built on an amd64 box
	// is never keyed as amd64; its flags name its triple too (--target), which moves every native archive's key without
	// a new version (#5xsd2ha). A wasm32 archive's key reads `GOOS` and `GOARCH` here too, though its bytes don't
	// depend on them, so a cross build misses that cache once and builds it again: it fails closed, never taking
	// another's.
	goos, goarch := BuildPlatform()
	return []string{"adamic-runtime-v8", "os " + goos, "arch " + goarch}
}

// runtimeSourceParts are what a runtime key reads of what is compiled: the system headers the compile reads, every
// flag, and every file of the runtime by what it holds.
func runtimeSourceParts(files []RuntimeFile, flags []string, headers string) []string {
	parts := []string{"headers " + headers}
	for _, flag := range flags {
		parts = append(parts, "flag "+flag)
	}
	for _, file := range files {
		parts = append(parts, fmt.Sprintf("file %s %x", file.Name, sha256.Sum256(file.Contents)))
	}
	return parts
}

// PartsKey hashes parts, each behind its length, so parts that join to the same bytes still key apart.
func PartsKey(parts []string) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%d:", len(parts))
	for _, part := range parts {
		fmt.Fprintf(hash, "%d:", len(part))
		hash.Write([]byte(part))
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// RuntimeRequestOf is the request for the archive these inputs compile, its parts read as the cache's key reads them.
func RuntimeRequestOf(
	files []RuntimeFile,
	flags []string,
	compiler string,
	version string,
	options Options,
) (RuntimeRequest, error) {
	resolved, resolveTargetError := ResolveTarget(options)
	if resolveTargetError != nil {
		return RuntimeRequest{}, resolveTargetError
	}
	// Where a build's notes go is nothing of the archive, so a request names none, and its options equal the variant's
	// that declares its product (runtimeproducts' sameResolved) whatever writer the build was handed.
	resolved.Notes = nil
	headers, headersReadError := HeadersRead(files, flags, compiler)
	if headersReadError != nil {
		return RuntimeRequest{}, headersReadError
	}
	var features []string
	for _, feature := range runtimeFeatures {
		if slicesContain(flags, "-D"+feature+"=1") {
			features = append(features, feature)
		}
	}
	return RuntimeRequest{
		Parts:    runtimeKeyParts(files, flags, compiler, version, headers),
		Portable: PortableKeyParts(files, flags, compiler, headers),
		Compiler: compiler,
		Archiver: ArchiverName(compiler),
		Features: features,
		Options:  resolved,
		Files:    files,
		Flags:    flags,
	}, nil
}

// PortableKeyParts are runtimeKeyParts as every machine spells them: without the compiler, its version and the
// archiver, which a caller keys by their reports, and with each header and flag that names a path inside the
// compiler's installation (clang's resource headers, a `WASI` sysroot) naming it from there as <compiler>/..., however
// this machine reached the compiler. A path outside it (the C library's headers) is the same path on every machine.
func PortableKeyParts(files []RuntimeFile, flags []string, compiler string, headers string) []string {
	installation := compilerInstallation(compiler)
	relocate := func(path string) string {
		resolved := path
		if real, resolveSymlinksError := filepath.EvalSymlinks(path); resolveSymlinksError == nil {
			resolved = real
		}
		if installation != "" {
			if relative, relativePathError := filepath.Rel(
				installation,
				resolved,
			); relativePathError == nil && relative != ".." && !strings.HasPrefix(relative, "../") {
				return "<compiler>/" + filepath.ToSlash(relative)
			}
		}
		return resolved
	}
	var lines []string
	for _, line := range strings.Split(headers, "\n") {
		if path, digest, found := strings.Cut(line, " "); found {
			line = relocate(path) + " " + digest
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	var relocated []string
	for _, flag := range flags {
		if sysroot, found := strings.CutPrefix(flag, "--sysroot="); found && sysroot != "" {
			flag = "--sysroot=" + relocate(sysroot)
		}
		relocated = append(relocated, flag)
	}
	return append(runtimePlatformParts(), runtimeSourceParts(files, relocated, strings.Join(lines, "\n"))...)
}

// compilerInstallation is the directory the compiler is installed in, as the system resolves it: the parent of the
// bin directory its program sits in (<ADAMIC_TOOLS>/llvm for <ADAMIC_TOOLS>/bin/clang, a link to llvm/bin/clang-20).
// "" when it can't be told, or is the root itself, which would name every path.
func compilerInstallation(compiler string) string {
	real, resolveSymlinksError := filepath.EvalSymlinks(compiler)
	if resolveSymlinksError != nil {
		return ""
	}
	installation := filepath.Dir(filepath.Dir(real))
	if installation == filepath.Dir(installation) {
		return ""
	}
	return installation
}

// CachedRuntime is the archive files compile to with flags and compiler, in the native cache directory cache, keyed
// by everything its compile reads (runtimeKey, the headers among them), built there on a miss under the key's lock
// (lockRuntime) and published whole by rename. A lock it builds without is said to notes, which no key reads.
func CachedRuntime(
	files []RuntimeFile,
	flags []string,
	compiler string,
	version string,
	cache string,
	notes io.Writer,
) (string, error) {
	headers, headersReadError := HeadersRead(files, flags, compiler)
	if headersReadError != nil {
		return "", headersReadError
	}
	directory := filepath.Join(cache, runtimeKey(files, flags, compiler, version, headers))
	library := filepath.Join(directory, "runtime.a")
	value, _ := runtimeBuilds.LoadOrStore(directory, &sync.Mutex{})
	lock, isLock := value.(*sync.Mutex)
	if !isLock {
		// Invariant: runtimeBuilds is this file's, and the LoadOrStore above is the one place it is stored to, always
		// with a *sync.Mutex.
		panic(fmt.Sprintf("native: runtimeBuilds holds a %T", value))
	}
	lock.Lock()
	defer lock.Unlock()
	if found, ok := CachedFile(library); ok {
		BuildLog("cArchive", "runtime.a", filepath.Base(directory), "hit", 0)
		return found, nil
	}
	if createDirectoryError := os.MkdirAll(cache, 0o755); createDirectoryError != nil {
		return "", fmt.Errorf("native: runtime cache: %w", createDirectoryError)
	}
	// Another process may be building this key: wait for it and look again, so a key every process misses together is
	// compiled once. A hit before the lock takes none, so finding an archive writes nothing.
	release := lockRuntime(directory, notes)
	defer release()
	if found, ok := CachedFile(library); ok {
		BuildLog("cArchive", "runtime.a", filepath.Base(directory), "hit", 0)
		return found, nil
	}
	temporary, temporaryDirectoryError := os.MkdirTemp(cache, ".build-")
	if temporaryDirectoryError != nil {
		return "", fmt.Errorf("native: %w", temporaryDirectoryError)
	}
	// Ignored: after a publish the directory is gone and there is nothing to remove; a build directory left behind
	// after a failure is named .build-<random>, which no key names and no lookup reads, so it costs disk, never an
	// archive.
	defer os.RemoveAll(temporary)
	if changeModeError := os.Chmod(temporary, 0o755); changeModeError != nil {
		return "", changeModeError
	}
	jobserver, defaultJobserverError := DefaultJobserver()
	if defaultJobserverError != nil {
		return "", defaultJobserverError
	}
	if compileRuntimeError := CompileRuntime(
		files,
		flags,
		compiler,
		temporary,
		1,
		jobserver,
		filepath.Base(directory),
	); compileRuntimeError != nil {
		return "", compileRuntimeError
	}
	// Publish everything together. A process that built without the lock may already have published this key; its
	// identical complete entry wins, while this process removes only its own temporary directory.
	if renameError := os.Rename(temporary, directory); renameError != nil {
		found, ok := CachedFile(library)
		if !ok {
			return "", fmt.Errorf("native: publishing runtime: %w", renameError)
		}
		return found, nil
	}
	return library, nil
}

// CompileRuntime compiles the runtime's files with flags into directory, up to workers translation units at once, each
// holding a token of jobserver (nil bounds none, and is never the process's), and archives them as runtime.a there, in
// the files' order whatever order they finished in. key is the archive's, which names each of its compiles and its
// archiving in the build log (BuildLog).
func CompileRuntime(
	files []RuntimeFile,
	flags []string,
	compiler string,
	directory string,
	workers int,
	jobserver *Jobserver,
	key string,
) error {
	// featuredFiles are files with adamic.h opening on the #define of each feature the flags turn on, copied before the
	// first one so the caller's files keep what they held.
	featuredFiles := files
	for _, feature := range runtimeFeatures {
		if slicesContain(flags, "-D"+feature+"=1") {
			featuredFiles = append([]RuntimeFile(nil), featuredFiles...)
			for index := range featuredFiles {
				if featuredFiles[index].Name == "adamic.h" {
					featuredFiles[index].Contents = append(
						[]byte("#define "+feature+" 1\n"),
						featuredFiles[index].Contents...,
					)
				}
			}
		}
	}

	// Headers live beside the archive, from the same snapshot that produced its objects.
	var sources []string
	for _, file := range featuredFiles {
		if writeError := os.WriteFile(filepath.Join(directory, file.Name), file.Contents, 0o644); writeError != nil {
			return writeError
		}
		if strings.HasSuffix(file.Name, ".c") {
			sources = append(sources, file.Name)
		}
	}
	if len(sources) == 0 {
		return fmt.Errorf("native: runtime has no C sources")
	}
	objects := make([]string, len(sources))
	failures := make([]error, len(sources))
	slots := make(chan struct{}, max(1, workers))
	var compiles sync.WaitGroup
	for index, source := range sources {
		slots <- struct{}{}
		compiles.Go(func() {
			defer func() { <-slots }()
			objects[index] = filepath.Join(directory, strings.TrimSuffix(source, ".c")+".o")
			// The build directory is random and the cache sits where each machine keeps it, so neither may reach an
			// object: mapped, and compiled from inside it, the archive's bytes are a function of its key (Oct 9: a
			// native product carried ~/.cache/adamic/runtime/.build-<random> in its debug info and never matched a
			// rebuild).
			arguments := append(
				append(append([]string{}, flags...), PrefixMaps(directory, "/adamic-runtime")...),
				"-c",
				source,
				"-o",
				objects[index],
			)
			command := ClangIn(directory, compiler, arguments...)
			var output []byte
			var clang time.Duration
			if holdError := jobserver.Hold(func() error {
				return Timed(&clang, func() (combinedOutputError error) {
					output, combinedOutputError = command.CombinedOutput()
					return combinedOutputError
				})
			}); holdError != nil {
				failures[index] = fmt.Errorf("native: compiling runtime %s: %w\n%s", source, holdError, output)
				return
			}
			BuildLog("cCompile", "runtime/"+source, key, "miss", clang)
		})
	}
	compiles.Wait()
	if compileError := errors.Join(failures...); compileError != nil {
		return compileError
	}
	// Each member carries no time: Apple's ar stamps the time it ran into a member's header, which ld's debug map
	// copies beside the member's name, so two builds of one program linked against runtimes archived a second apart
	// differed (TestBuildIsTheSameFromAnyDirectory on a Mac, Oct 12). ZERO_AR_DATE has it write zero; llvm-ar writes
	// zero anyway.
	arguments := append([]string{"rcs", filepath.Join(directory, "runtime.a")}, objects...)
	archive := toolchain.Command(ArchiverName(compiler), arguments...)
	archive.Env = append(archive.Env, "ZERO_AR_DATE=1")
	var archiving time.Duration
	var output []byte
	if timedError := Timed(
		&archiving,
		func() (combinedOutputError error) {
			output, combinedOutputError = archive.CombinedOutput()
			return combinedOutputError
		},
	); timedError != nil {
		return fmt.Errorf("native: archiving runtime: %w\n%s", timedError, output)
	}
	BuildLog("cArchive", "runtime.a", key, "miss", archiving)
	return nil
}

// PrefixMaps maps directory to name in everything a compile records of a path (debug info, __FILE__), under each
// spelling of it: as given, and as the system resolves it, which clang may record instead (macOS's temporary and cache
// directories sit under /var, a link to /private/var, and a build there kept its directory, landable-12 on a Mac).
func PrefixMaps(directory, name string) []string {
	maps := []string{"-ffile-prefix-map=" + directory + "=" + name}
	if real, resolveSymlinksError := filepath.EvalSymlinks(
		directory,
	); resolveSymlinksError == nil && real != directory {
		maps = append(maps, "-ffile-prefix-map="+real+"="+name)
	}
	return maps
}

// ClangIn is every clang adamic runs to compile or link (compiler, a path or a name toolchain resolves), in directory:
// arguments, and after them the maps that take the compiler's installation and any sysroot out of everything the
// compile records of a path (toolMaps). The prefix maps beside a call take its own directories out; these take the
// tools out, in one place, so no compile can forget them.
func ClangIn(directory string, compiler string, arguments ...string) *exec.Cmd {
	return toolchain.CommandIn(
		directory,
		compiler,
		append(append([]string{}, arguments...), toolMaps(compiler, arguments)...)...,
	)
}

// toolMaps map where the compiler is installed to /adamic-compiler, and any --sysroot in arguments to /adamic-sysroot,
// in everything a compile records of a path. clang records the include directories it searches in debug info
// (.debug_line_str), and its own headers sit under its installation: built with the tools at two places, one key built
// two sets of bytes that differed by exactly those paths (Hot x86, #8wgk65j). A key names the compiler by what it
// reports and its headers from <compiler> (PortableKeyParts), never where it sits, so neither may reach the bytes. The
// installation is read from the compiler's own path, never the environment.
func toolMaps(compiler string, arguments []string) []string {
	program := compiler
	if !filepath.IsAbs(compiler) {
		if path, pathError := toolchain.Path(compiler); pathError == nil {
			program = path
		}
	}
	var maps []string
	if installation := compilerInstallation(program); installation != "" {
		maps = append(maps, PrefixMaps(installation, "/adamic-compiler")...)
	}
	for _, argument := range arguments {
		if sysroot, found := strings.CutPrefix(argument, "--sysroot="); found && sysroot != "" {
			maps = append(maps, PrefixMaps(sysroot, "/adamic-sysroot")...)
		}
	}
	return maps
}

// headerScans holds each process's scan of the headers a runtime's compile reads, per sources, flags and compiler, so
// clang -M runs once for them. The scan is found by those, never by the headers, so what it lists is checked against
// what each header holds now before it's handed out (headersHold): a header rewritten while the process runs scans
// again, and the headers part moves with it.
var headerScans sync.Map

type headerScan struct {
	lock      sync.Mutex
	scanned   bool
	headers   string
	scanError error
}

// HeadersRead is every header outside the runtime's own sources that compiling them reads, as the compiler lists its
// dependencies (-M): the C library's headers and the compiler's own, each by its path and the sha256 of what it holds.
// A traced build reads the runtime cache as no entry, as it reads Go's build cache (#vt46geg), and only an address of
// everything the compile read makes that safe: these headers are the one part the sources, flags and compiler don't
// name. A scan the memo holds is the answer only while every header it lists still holds what it hashed; a failed scan
// is the answer as it was, since nothing it listed can be checked.
func HeadersRead(files []RuntimeFile, flags []string, compiler string) (string, error) {
	value, _ := headerScans.LoadOrStore(runtimeKey(files, flags, compiler, "", ""), &headerScan{})
	scan, isScan := value.(*headerScan)
	if !isScan {
		// Invariant: headerScans is this file's, and the LoadOrStore above is the one place it is stored to, always
		// with a *headerScan.
		panic(fmt.Sprintf("native: headerScans holds a %T", value))
	}
	scan.lock.Lock()
	defer scan.lock.Unlock()
	if scan.scanned && (scan.scanError != nil || headersHold(scan.headers)) {
		return scan.headers, scan.scanError
	}
	scan.headers, scan.scanError = scanHeaders(files, flags, compiler)
	scan.scanned = true
	return scan.headers, scan.scanError
}

// headersHold says whether every header of a scan (scanHeaders' lines, each a path and the sha256 of what it held)
// still holds what it did: one that moved, or can't be read, means the scan is another one now.
func headersHold(headers string) bool {
	if headers == "" {
		return true
	}
	for _, line := range strings.Split(headers, "\n") {
		separator := strings.LastIndex(line, " ")
		if separator < 0 {
			return false
		}
		contents, readError := os.ReadFile(line[:separator])
		if readError != nil || fmt.Sprintf("%x", sha256.Sum256(contents)) != line[separator+1:] {
			return false
		}
	}
	return true
}

// scanHeaders is HeadersRead's scan: clang -M over the runtime's sources, split into as many runs as this machine has
// CPUs, each holding a token of the process's jobserver (scanHeadersIn).
func scanHeaders(files []RuntimeFile, flags []string, compiler string) (string, error) {
	jobserver, defaultJobserverError := DefaultJobserver()
	if defaultJobserverError != nil {
		return "", defaultJobserverError
	}
	return scanHeadersIn(files, flags, compiler, runtime.NumCPU(), jobserver)
}

// scanHeadersIn lists the headers as scanHeaders does, its sources split into at most runs groups in their order, each
// group one clang -M run holding a token of jobserver (nil bounds none), the runs at once. One clang run over every
// source runs their scans one after another, 87 of about 15 ms each on every build that keys the archive (#az92fg0:
// 1.27 s of a warm hello world's 1.46 s). Each run passes the same flags, so each source's scan is the one a single run
// makes of it, and the headers are listed by path, sorted and once each, so how the sources were split reaches nothing
// listed.
func scanHeadersIn(
	files []RuntimeFile,
	flags []string,
	compiler string,
	runs int,
	jobserver *Jobserver,
) (string, error) {
	directory, temporaryDirectoryError := os.MkdirTemp("", "adamic-runtime-headers-")
	if temporaryDirectoryError != nil {
		return "", fmt.Errorf("native: runtime headers: %w", temporaryDirectoryError)
	}
	// Ignored: the directory holds only copies of the runtime's files for clang -M to read, in the system's
	// temporary directory, so one left behind costs disk and changes no scan.
	defer os.RemoveAll(directory)
	var sources []string
	for _, file := range files {
		if writeError := os.WriteFile(filepath.Join(directory, file.Name), file.Contents, 0o644); writeError != nil {
			return "", fmt.Errorf("native: runtime headers: %w", writeError)
		}
		if strings.HasSuffix(file.Name, ".c") {
			sources = append(sources, file.Name)
		}
	}
	if len(sources) == 0 {
		return "", nil
	}
	groups := min(max(1, runs), len(sources))
	outputs := make([][]byte, groups)
	failures := make([]error, groups)
	var scans sync.WaitGroup
	for run := range groups {
		group := sources[run*len(sources)/groups : (run+1)*len(sources)/groups]
		scans.Go(func() {
			command := ClangIn(directory, compiler, append(append(append([]string{}, flags...), "-M"), group...)...)
			holdError := jobserver.Hold(func() (outputError error) {
				outputs[run], outputError = command.Output()
				return outputError
			})
			if holdError != nil {
				var exit *exec.ExitError
				if errors.As(holdError, &exit) {
					failures[run] = fmt.Errorf("native: listing the runtime's headers: %w\n%s", holdError, exit.Stderr)
				} else {
					failures[run] = fmt.Errorf("native: listing the runtime's headers: %w", holdError)
				}
			}
		})
	}
	scans.Wait()
	if listError := errors.Join(failures...); listError != nil {
		return "", listError
	}
	seen := map[string]bool{}
	var headers []string
	// Joined by a newline, so a run whose rules end without one never fuses its last header with the next run's first
	// rule, which Dependencies would read as no header at all.
	for _, name := range Dependencies(bytes.Join(outputs, []byte("\n"))) {
		if !filepath.IsAbs(name) {
			name = filepath.Join(directory, name)
		}
		name = filepath.Clean(name)
		if seen[name] || strings.HasPrefix(name, directory+string(filepath.Separator)) {
			continue
		}
		seen[name] = true
		contents, readError := os.ReadFile(name)
		if readError != nil {
			return "", fmt.Errorf("native: runtime header %s: %w", name, readError)
		}
		headers = append(headers, fmt.Sprintf("%s %x", name, sha256.Sum256(contents)))
	}
	sort.Strings(headers)
	return strings.Join(headers, "\n"), nil
}

// Dependencies are the prerequisites of make rules as clang -M writes them: "object: source header ...", a line
// continued by a backslash, a space inside a path escaped by one.
func Dependencies(rules []byte) []string {
	var names []string
	for _, line := range strings.Split(strings.ReplaceAll(string(rules), "\\\n", " "), "\n") {
		_, prerequisites, found := strings.Cut(line, ": ")
		if !found {
			continue
		}
		var name strings.Builder
		for index := 0; index < len(prerequisites); index++ {
			switch character := prerequisites[index]; {
			case character == '\\' && index+1 < len(prerequisites) && prerequisites[index+1] == ' ':
				name.WriteByte(' ')
				index++
			case character == ' ' || character == '\t':
				if name.Len() > 0 {
					names = append(names, name.String())
					name.Reset()
				}
			default:
				name.WriteByte(character)
			}
		}
		if name.Len() > 0 {
			names = append(names, name.String())
		}
	}
	return names
}

// RuntimeLinkFlags retains every translation unit, as Build did when linking the object files
// directly. In particular a count-reporting destructor must run even for an empty main. Which linker's spelling is
// the build's platform's (DarwinBuild).
func RuntimeLinkFlags(library string) []string {
	if DarwinBuild() {
		return []string{"-Xlinker", "-force_load", "-Xlinker", library}
	}
	return []string{"-Xlinker", "--whole-archive", library, "-Xlinker", "--no-whole-archive"}
}

// MathLinkFlags link libm, which a program's own C calls where its numbers need it (fmod for % on doubles, #pc29n2k).
// On macOS it is libSystem's, and a wasm32-wasi link names it as it always has. On Linux it is a library of its own,
// and named plainly it loads at every start whether or not anything calls it: hello world calls none of it, since the
// runtime's Math is V8's ported in, and paid 53 to 54 microseconds a start for the load, about a quarter of what it
// spent over C's (#7z36qn6, J-bcbj5q8). --as-needed keeps it only when something linked before it references it, and
// --no-as-needed after it leaves every library a later flag names as that flag names it.
func MathLinkFlags(options Options) []string {
	if DarwinBuild() || options.Target == "wasm32-wasi" {
		return []string{"-lm"}
	}
	return []string{"-Wl,--as-needed", "-lm", "-Wl,--no-as-needed"}
}

func slicesContain(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// BuildLog appends one line about a clang step to $ADAMIC_BUILD_LOG when it is set, beside buildcache's census lines
// (internal/buildcache's record): '<kind> <name> <key12> hit|miss|off <seconds>'. kind is cCompile for a translation
// unit, cArchive for the runtime's archive, cLink for a link, and cBuild for one clang call that compiles a program's
// one unit and links it (a `WASI` module's build, or a lean build's off macOS), so neither half is taken for the other.
// Where main.c's compile is keyed (objectTrustVariable), cPreprocess is the preprocessing its key reads, and cRecheck
// the preprocessing again after a miss's compile with the look again at every file the first read.
// name is the unit, archive or output it made; key12 is the first 12 of the cache key the step was looked up by, or -
// when nothing keys it. hit is an object or archive the cache held, miss one made into the cache, off a step that read
// no cache. seconds is how long the tool ran for it, a wait for a compile token left out: a split unit's hit is its
// preprocessing, an archive's hit runs nothing and is 0, and an archive's miss is ar alone, its units' compiles each on
// their own cCompile line. Loom reads these lines to put C compile and link on a run's critical path (#s0jdsaa); every
// reader of the census matches its own kind of line, so these pass them by.
//
// It lives in this file because CompileRuntime reaches it, and an archive's product declares the files its build
// reaches (runtimeproducts' runtimeFiles, held by TestTheRuntimeBuildReachesOnlyItsDeclaredFiles).
//
// The line never reaches what is built: nothing it writes is an input to clang, and a log that can't be opened writes
// nothing and fails nothing, as record's doesn't.
func BuildLog(kind, name, key, outcome string, seconds time.Duration) {
	path := os.Getenv("ADAMIC_BUILD_LOG")
	if path == "" {
		return
	}
	shownKey := key
	if key == "" {
		shownKey = "-"
	}
	// Every whitespace character in name becomes _, so an output path holding a tab or a newline can neither split the
	// line nor write a second one.
	line := fmt.Sprintf(
		"%s %s %s %s %.3f\n",
		kind,
		strings.Join(strings.Fields(name), "_"),
		shownKey[:min(12, len(shownKey))],
		outcome,
		seconds.Seconds(),
	)
	if file, openError := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); openError == nil {
		// Ignored: the log never reaches what is built, so a line that doesn't land fails nothing, as record's doesn't.
		file.WriteString(line)
		// Ignored: as the line above, a log left unclosed fails nothing that is built.
		file.Close()
	}
}

// Timed runs step and adds how long it took to total.
//
// Mutates: total is where the caller sums the time of its steps, so each one Timed runs adds to it.
func Timed(total *time.Duration, step func() error) error {
	started := time.Now()
	stepError := step()
	*total += time.Since(started)
	return stepError
}
