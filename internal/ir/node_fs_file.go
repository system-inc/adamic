package ir

// NodeFSFile is a host operation. Arguments are evaluated in order and borrowed
// during the call; watchFile, fs.watch and FSWatcher.on additionally retain their
// listener until cancellation, close or loop shutdown (RetainsListener). Results are owned.
// fs.watch's result is an FSWatcher host object the runtime also holds while it's open.
// Environment assignment and delete mutate live process state, returning the assigned string
// and true respectively. Every operation except raw output, environment operations and platform
// reads, exists, the Stats/Date time observations and the timer operations may throw.
// date_iso_string may throw RangeError for an invalid Date.
// watchFile also throws a coded type error for an explicitly undefined interval.
// host_require_missing, a require of a module that isn't installed, always throws: Node's
// MODULE_NOT_FOUND for its specifier.
// host_inspector_unavailable also always throws, on every target, including `WASI`.
// set_timeout's arguments are its callback, its delay and the extra arguments the callback is
// called with, all of which the timer provider retains until the timeout fires or is cleared, and
// CallbackType is the checker's id of the callback's type, whose layout its thunk packs those extra
// arguments by. Its result is the Timeout. clear_timeout's one argument is any value.
type NodeFSFile struct {
	Operation    string
	Arguments    []Expression
	Of           Type
	CallbackType int
}

func (call NodeFSFile) Type() Type { return call.Of }

// HostForwardStop is the whole run-time NotYet, keyless, setTimeout's value stops in when it's called
// with more arguments than its callback, delay and label (Adamic's ruling on #995spev, Nov 13 05:48Z),
// which Node's variadic setTimeout would hand the callback. Lowering's closure checks its count at its
// entry on both backends; #8q1pjsp lifts it.
const HostForwardStop = "a host function called with more arguments than it forwards isn't built yet"

// RetainsListener reports whether the host keeps a function value it's handed past the call and
// calls it later from the loop: the scheduler must run, and what the listener reaches escapes.
func (call NodeFSFile) RetainsListener() bool {
	return call.Operation == "host_watch_file" ||
		call.Operation == "host_watch" ||
		call.Operation == "host_watch_on" ||
		call.Operation == "set_timeout"
}

func (call NodeFSFile) MayThrow() bool {
	switch call.Operation {
	case "host_stdout_columns", "host_stdout_is_tty", "host_stdout_write", "host_env", "host_platform", "host_env_set",
		"host_env_delete", "exists", "is_file", "is_directory", "is_symbolic_link", "date_new", "date_now", "date_time",
		"time_now", "set_timeout", "clear_timeout":
		return false
	}
	// A Stats field's read (StatsFieldOperations) reads a slot.
	for _, operation := range StatsFieldOperations {
		if call.Operation == operation {
			return false
		}
	}
	return true
}

func (NodeFSFile) node() {}
