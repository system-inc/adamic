package native_runtime

// A RuntimeRequest is one archive of the embedded runtime a build links, as a supplier (SupplyRuntimes) is asked for
// it. Parts are everything its key reads, as runtimeKey hashes them (runtimeKeyParts), spelled as this machine reaches
// them. Portable are the same parts as every machine spells them, for a key that travels: Compiler and Archiver are
// left for the caller to key by what they report, and every path inside the compiler's installation is named from
// it, so a runner reaching clang through $ADAMIC_TOOLS/bin keys as Workshop does through ~/.adamic-tools/bin
// (#94aa17s's class: type_aware's native keyed apart on the two). Features and Options are what asked for it, Options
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
