package unit_key

// The two ways a unit's key holds the Go modules its build reaches.
const (
	// modulesByEntries holds a graph's entry and one entry for each module the build reaches, each valued from the
	// graph's go.mod, go.sum and go.work.sum lines that name it and the version go selects of it (module_graph), so a
	// bump of a module no package of the unit reaches moves nothing.
	modulesByEntries = "entries"
	// modulesByFiles holds every module's go.mod and go.sum, and the workspace's go.work and go.work.sum, whole, as
	// every key did before entries: the way when the tree's files can't stand for what go builds with.
	modulesByFiles = "files"
)

// A moduleKeying is the part of a unit's key that holds its Go modules: its hash, the way it was made, and, when that
// was by files, why entries couldn't stand.
type moduleKeying struct {
	hash string
	way  string
	// whole is the reason the modules are keyed by files whole, empty when they are keyed by entries.
	whole string
	// matcher is the tree's files the part is valued from: the graph's files by entries, whose lines its entries hold,
	// and each module file it hashes whole by files. It is held by pointer so a keying stays comparable, one keying of
	// a set of modules being the very one the keyer kept (moduleKeyOfRunning).
	matcher *PathMatcher
}
