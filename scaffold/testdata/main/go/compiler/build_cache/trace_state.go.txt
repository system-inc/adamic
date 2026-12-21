package build_cache

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
)

// traceState follows a trace: which thread belongs to which process, each process's parent and working directory,
// which threads are keying, every process's reads outside keying, and each build's window.
type traceState struct {
	facts      *traceFacts
	process    map[int]int
	parent     map[int]int
	directory  map[int]string
	keying     map[int]int
	keyingTree map[int]bool
	reads      map[int]map[string]*pathReads
	writers    map[string][]writer
	treeWrites map[string]bool
	sequence   int
	waiting    map[int][]traceCall
	unfinished map[int]string
	open       map[string]int
	ended      map[string]map[string]int
	// lastReads is each ended build's paths by when they were last read in its window, and endedAt when it ended.
	lastReads map[string]map[string]int
	endedAt   map[string]int
	// windowOpened is when each build's window opened, the sequence of the last read before it, and windowOwner the
	// process it is open for; lastOpened is the newest opening. A lean build's window is its reads (#mmpt615), and what
	// its processes wrote before it opened is never its own output (madeBy), so a writer is kept once a process for
	// each opening (record).
	windowOpened, windowOwner map[string]int
	lastOpened                int
	// windowLate are the windows the trace opened late, their build-begin from a thread it placed after the marker,
	// with no process the build's id names to open them for at the marker (openEarly): their owner's other threads may
	// have read meanwhile, outside them, so a lean build's reads are its superset. misowned are those opened at the
	// marker for the process the id names, whose marker's thread the trace then placed in another (Mentat's M2 and S1).
	windowLate, misowned map[string]bool
	order                []string
	lost                 []string
	started              bool
	// command is the command strace ran, the trace's first process; commandStatus its exit status, -1 until it exits.
	command, commandStatus int
	// runReads is everything the run read, the command's reads and every process's it started, taken as the command
	// exits (snapshot), and runLast when each path was last read (#sfqdxvy). Nil until it exits.
	runReads, runLast map[string]int
	// outside is each process's reads made outside every open build window, and windows each build's reads inside its
	// window, by its owner and the processes it started. runOutside and runOutsideLast are the run's reads outside
	// every window, taken as runReads is: the test read set's. A build's reads are its product's, never the test's, so
	// a test that built its products and one that found them record one set (#mmpt615, Node's ruling: the 111 test sets
	// #s57yq6y's A/B moved differed only by their products' reads, a build's content reads in one run, the test's own
	// stat of the same files in the other).
	outside                    map[int]map[string]*pathReads
	windows                    map[string]map[string]*pathReads
	runOutside, runOutsideLast map[string]int
}

func (state *traceState) read(trace io.Reader) error {
	scanner := bufio.NewScanner(trace)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		state.line(scanner.Text())
	}
	if scanError := scanner.Err(); scanError != nil {
		return scanError
	}
	for pid, calls := range state.waiting {
		if len(calls) > 0 {
			state.lost = append(state.lost, fmt.Sprintf(
				"a lost trace: process %d's %d calls, which the trace never placed under a parent",
				pid,
				len(calls),
			))
		}
	}
	for id := range state.open {
		state.lost = append(state.lost, "a lost trace: build "+id+" never ended in the trace")
	}
	sort.Strings(state.lost)
	return nil
}

func (state *traceState) line(text string) {
	number, rest, ok := splitTraceLine(text)
	if !ok {
		return
	}
	// Ignored: number is digits alone (splitTraceLine), which parse unless past int's range, where no pid is.
	pid, _ := strconv.Atoi(number)
	if isExit(rest) {
		if code, exited := strings.CutPrefix(
			rest,
			"+++ exited with ",
		); exited && state.started && pid == state.command {
			// Ignored: isExit took the code as digits alone, and an exit status is at most 255.
			state.commandStatus, _ = strconv.Atoi(strings.TrimSuffix(code, " +++"))
		}
		state.exited(pid)
		return
	}
	if strings.HasSuffix(rest, "<unfinished ...>") {
		state.unfinished[pid] = strings.TrimSpace(strings.TrimSuffix(rest, "<unfinished ...>"))
		return
	}
	if tail, resumed := resumedTail(rest); resumed {
		start, ok := state.unfinished[pid]
		if !ok {
			return
		}
		delete(state.unfinished, pid)
		if strings.HasPrefix(tail, ")") || strings.HasPrefix(tail, ",") {
			rest = start + tail
		} else {
			rest = start + " " + tail
		}
	}
	call, ok := parseCall(rest)
	if !ok {
		return
	}
	state.handle(traceCall{
		pid:       pid,
		call:      call.call,
		arguments: call.arguments,
		value:     call.value,
		opened:    call.opened,
		errno:     call.errno,
	})
}

func (state *traceState) handle(call traceCall) {
	if !state.started {
		// The first process in the trace is the command strace ran, in the directory it ran from.
		state.started = true
		state.command = call.pid
		state.process[call.pid] = call.pid
		state.reads[call.pid] = map[string]*pathReads{}
		workingDirectory, workingDirectoryError := os.Getwd()
		if workingDirectoryError != nil {
			// A relative path the command names can't be placed, so its reads can't be valued: the run is lost.
			state.lost = append(
				state.lost,
				"a lost trace: the directory the command ran from can't be read: "+workingDirectoryError.Error(),
			)
		}
		state.directory[call.pid] = workingDirectory
	}
	process, known := state.process[call.pid]
	if !known {
		state.openEarly(call)
		call.queued = true
		state.waiting[call.pid] = append(state.waiting[call.pid], call)
		return
	}
	if forkCalls[call.call] {
		child, parseError := strconv.Atoi(call.value)
		if parseError != nil || child <= 0 {
			return
		}
		if strings.Contains(call.arguments, "CLONE_THREAD") {
			state.process[child] = process
		} else {
			state.process[child] = child
			state.parent[child] = process
			state.directory[child] = state.directory[process]
			state.reads[child] = map[string]*pathReads{}
			state.keyingTree[child] = state.keying[call.pid] > 0 || state.keyingTree[process]
		}
		waiting := state.waiting[child]
		delete(state.waiting, child)
		for _, earlier := range waiting {
			state.handle(earlier)
		}
		return
	}
	var name string
	kind := 0
	switch {
	case call.call == "fchdir":
		if decoded, ok := descriptorPath(call.arguments); ok && call.value == "0" {
			state.directory[process] = unescape(decoded)
		}
		return
	case call.call == "getdents64" || call.call == "getdents":
		decoded, ok := descriptorPath(call.arguments)
		if !ok {
			return
		}
		name, kind = filepath.Clean(unescape(decoded)), readListing
	default:
		var rest string
		var crossed []string
		name, rest, crossed = target(call.call, call.arguments, state.directory[process])
		if name == "" {
			return
		}
		// Each link a `..` stepped back out of decided where the call landed, so it's read, as a lookup of the link
		// (throughLink keys it by where it points): chg_6p4j4p8f's link-deep/.. landed in nested, through link-deep.
		for _, link := range crossed {
			state.record(call.pid, process, link, readStat)
		}
		if strings.HasPrefix(name, traceMarker) {
			state.marker(call.pid, process, strings.TrimPrefix(name, traceMarker), call.queued)
			return
		}
		failed := call.value == "-1"
		if failed && call.errno != "ENOENT" && call.errno != "ENOTDIR" {
			return
		}
		if call.call == "chdir" {
			if !failed {
				state.directory[process] = name
			}
			return
		}
		kind = readKind(call.call, rest, failed)
		if kind == readWrite || kind&readWrite != 0 {
			if second := secondTarget(call.call, rest, state.directory[process]); second != "" {
				state.record(call.pid, process, second, readWrite)
			}
		}
		if call.call == "symlink" || call.call == "symlinkat" {
			// The first argument is what the link says, not a path the call touches.
			return
		}
		// What an open resolved to, as the kernel names the descriptor: a read through a symbolic link reads its
		// target. Not for a machine file, which is keyed as itself and valued through its link (classifyPath): WSL
		// makes /etc/resolv.conf a link to /mnt/wsl/resolv.conf, a place no key can name, and every traced store
		// lookup's DNS read refused its product (Workshop, Oct 12: 866 of 866 in the smoke's tree).
		if opened := filepath.Clean(unescape(call.opened)); call.opened != "" &&
			filepath.IsAbs(opened) &&
			opened != name &&
			!strings.HasSuffix(opened, " (deleted)") &&
			!state.facts.machine(name) {
			state.record(call.pid, process, opened, kind)
		}
	}
	state.record(call.pid, process, name, kind)
}

func (state *traceState) record(pid, process int, name string, kind int) {
	if kind&readExec != 0 {
		state.facts.ran[name] = true
	}
	if kind&readContent != 0 {
		state.facts.opened[name] = true
	}
	if state.keying[pid] > 0 || state.keyingTree[process] {
		return
	}
	state.sequence++
	if kind&readWrite != 0 {
		// A process's first write since the newest window opened, so a window sees whether its processes wrote a path
		// after it opened (madeBy).
		if !slices.ContainsFunc(
			state.writers[name],
			func(other writer) bool { return other.process == process && other.sequence > state.lastOpened },
		) {
			state.writers[name] = append(state.writers[name], writer{process, state.sequence})
		}
		// A write into the tree by any process of the run means what was read isn't the tree that is keyed.
		if relative, ok := state.facts.inTree(name); ok && !unkeyed(relative) && !isGit(relative) {
			state.treeWrites[relative] = true
		}
	}
	if state.reads[process] == nil {
		state.reads[process] = map[string]*pathReads{}
	}
	noteRead(state.reads[process], name, kind, state.sequence)
	// Its place: inside every open build window whose owner is process or started it, else outside them all.
	inside := false
	for id, owner := range state.open {
		if state.descends(process, owner) {
			inside = true
			noteRead(state.windows[id], name, kind, state.sequence)
		}
	}
	if !inside {
		if state.outside[process] == nil {
			state.outside[process] = map[string]*pathReads{}
		}
		noteRead(state.outside[process], name, kind, state.sequence)
	}
}

func (state *traceState) marker(pid, process int, marker string, queued bool) {
	event, id, _ := strings.Cut(marker, "/")
	switch event {
	case "key-begin":
		state.keying[pid]++
	case "key-end":
		if state.keying[pid] > 0 {
			state.keying[pid]--
		}
	case "build-begin":
		if _, opened := state.windows[id]; opened {
			// Opened at the marker, for the process the id names (openEarly): the thread it came from is that
			// process's.
			if owner := state.windowOwner[id]; owner != process {
				state.windowLate[id] = true
				if _, open := state.open[id]; open {
					state.open[id], state.windowOwner[id] = process, process
				} else {
					state.misowned[id] = true
				}
			}
			return
		}
		state.openWindow(id, process)
		if queued {
			state.windowLate[id] = true
		}
	case "build-end":
		owner, ok := state.open[id]
		if !ok {
			return
		}
		delete(state.open, id)
		snapshot, last := state.snapshot(owner)
		state.ended[id], state.lastReads[id], state.endedAt[id] = snapshot, last, state.sequence
		state.order = append(state.order, id)
	}
}

// openWindow opens build id's window for owner, now.
func (state *traceState) openWindow(id string, owner int) {
	state.open[id] = owner
	state.windows[id] = map[string]*pathReads{}
	state.windowOpened[id], state.windowOwner[id], state.lastOpened = state.sequence, owner, state.sequence
}

// openEarly opens a build's window at its build-begin marker when the trace hasn't placed the marker's thread yet
// (strace -f often prints a new thread's first call before its parent's clone returns), for the process the build's id
// names, when the trace knows that process: the reads its placed threads make before the thread is placed are the
// window's, never outside it (Mentat's M2). A process it doesn't know yet has no placed thread to read meanwhile, and
// its marker opens the window when its thread is placed, late (windowLate).
func (state *traceState) openEarly(call traceCall) {
	name, _, _ := target(call.call, call.arguments, "")
	marker, ok := strings.CutPrefix(name, traceMarker)
	if !ok {
		return
	}
	event, id, _ := strings.Cut(marker, "/")
	if _, opened := state.windows[id]; event != "build-begin" || opened {
		return
	}
	if owner, ok := buildProcess(id); ok && state.process[owner] == owner {
		state.openWindow(id, owner)
	}
}

// snapshot is everything owner and the processes it started read so far, by kinds, with when each path was last read,
// but what they wrote before reading it: that is the owner's own output, never an input. Only the owner's own processes
// make output for it; what a sibling or a process above it wrote is an input like any other (a sibling's product, a
// generated file). A product is always a product, whoever wrote it.
func (state *traceState) snapshot(owner int) (map[string]int, map[string]int) {
	return state.snapshotOf(state.reads, owner)
}

// snapshotOf is snapshot over processes' reads of one place, every read or those outside every build window.
func (state *traceState) snapshotOf(
	processes map[int]map[string]*pathReads,
	owner int,
) (map[string]int, map[string]int) {
	snapshot, last := map[string]int{}, map[string]int{}
	for other, reads := range processes {
		if !state.descends(other, owner) {
			continue
		}
		for name, found := range reads {
			kinds := found.kinds
			if kinds&^readWrite != 0 &&
				!underAny(name, state.facts.caches) &&
				state.madeBy(owner, name, 0, found.firstRead) {
				kinds &= readWrite
			}
			if kinds != 0 {
				snapshot[name] |= kinds
				last[name] = max(last[name], found.lastRead)
			}
		}
	}
	return snapshot, last
}

// windowSnapshot is snapshot over build id's window alone: what its owner and the processes it started read while the
// build was open, by kinds, with when each path was last read, but what they wrote after the window opened and before
// reading it. A write before the window is never the build's own output: the reads behind those bytes are outside the
// window, so the file reads by content (Mentat's M1: a test that writes a fixed path from its own case and builds from
// it).
func (state *traceState) windowSnapshot(id string) (map[string]int, map[string]int) {
	owner, opened := state.windowOwner[id], state.windowOpened[id]
	snapshot, last := map[string]int{}, map[string]int{}
	for name, found := range state.windows[id] {
		kinds := found.kinds
		if kinds&^readWrite != 0 &&
			!underAny(name, state.facts.caches) &&
			state.madeBy(owner, name, opened, found.firstRead) {
			kinds &= readWrite
		}
		if kinds != 0 {
			snapshot[name] |= kinds
			last[name] = max(last[name], found.lastRead)
		}
	}
	return snapshot, last
}

// leanReads is a lean build's reads (#mmpt615, Node's ruling): its window, and every file its declared Files name, as
// the tree carries them, each directory by its listing and every file under it by its content, read or not. A lean
// build may use its declared files' bytes taken before its window (native's runtime archives snapshot the runtime's
// files as the request is made, and compile the copies), so they are its reads whatever the window holds. A declared
// path that isn't there is read as absent. One it can't read whole is the reason it can't be keyed, never dropped: a
// file or a directory the tree doesn't carry, or one that can't be read (Mentat's S2, Node's must), since the build may
// have taken its bytes before its window, and the key would lack them.
func (state *traceState) leanReads(
	entry journalEntry,
	window, last map[string]int,
	end int,
) (map[string]int, map[string]int, string) {
	reads, lastReads := maps.Clone(window), maps.Clone(last)
	add := func(name string, kind int) {
		reads[name] |= kind
		lastReads[name] = max(lastReads[name], end)
	}
	root := cmp.Or(entry.Root, state.facts.root)
	for _, declared := range entry.Declared {
		start := declared
		if !filepath.IsAbs(start) {
			start = filepath.Join(root, filepath.FromSlash(declared))
		}
		walkError := filepath.WalkDir(start, func(name string, found fs.DirEntry, pathError error) error {
			switch {
			case pathError != nil &&
				name == start &&
				(errors.Is(pathError, fs.ErrNotExist) || errors.Is(pathError, syscall.ENOTDIR)):
				add(name, readAbsent)
				return nil
			case pathError != nil:
				return pathError
			case found.IsDir() && found.Name() == ".git":
				return filepath.SkipDir
			case found.IsDir():
				if name != start && !Tracked(root, name, true) {
					return fmt.Errorf("%s is a directory the tree doesn't carry", name)
				}
				add(name, readListing)
			case Tracked(root, name, false):
				add(name, readContent)
			case !unkeyed(name):
				return fmt.Errorf("%s is a file the tree doesn't carry", name)
			}
			return nil
		})
		if walkError != nil {
			return nil, nil, fmt.Sprintf("declared %s can't be read whole: %v", declared, walkError)
		}
	}
	return reads, lastReads, ""
}

// madeBy says whether owner or a process it started wrote name, or a directory above it, after since and before first
// reading it.
func (state *traceState) madeBy(owner int, name string, since, firstRead int) bool {
	for at := name; at != "/" && at != "."; at = filepath.Dir(at) {
		for _, wrote := range state.writers[at] {
			if since < wrote.sequence && wrote.sequence < firstRead && state.descends(wrote.process, owner) {
				return true
			}
		}
	}
	return false
}

func (state *traceState) descends(process, ancestor int) bool {
	// at is the process the climb from process has reached.
	at := process
	for steps := 0; steps < 1<<16; steps++ {
		if at == ancestor {
			return true
		}
		parent, ok := state.parent[at]
		if !ok {
			return false
		}
		at = parent
	}
	return false
}

// exited folds an ended process's reads into its nearest live ancestor, which every build that could include them
// includes too, and forgets its threads, so a reused pid is placed by its own fork.
func (state *traceState) exited(pid int) {
	process, ok := state.process[pid]
	if ok && process == pid && pid == state.command && state.started {
		// The whole run's reads, and those outside every build window, the test read set's, before the command's own
		// fold away with it.
		state.runReads, state.runLast = state.snapshot(pid)
		state.runOutside, state.runOutsideLast = state.snapshotOf(state.outside, pid)
	}
	delete(state.process, pid)
	delete(state.keying, pid)
	if !ok || process != pid {
		return
	}
	reads, outside := state.reads[pid], state.outside[pid]
	delete(state.reads, pid)
	delete(state.outside, pid)
	delete(state.directory, pid)
	// A process that outlives the command has no live ancestor left to fold into: its reads join the run's, since the
	// test read set is everything the run read, whenever it read it (Mentat's review of 8.8).
	defer func() {
		if state.runReads == nil || pid == state.command {
			return
		}
		for ancestor, ok := state.parent[pid]; ok; ancestor, ok = state.parent[ancestor] {
			if _, live := state.reads[ancestor]; live {
				return
			}
		}
		state.joinRun(state.runReads, state.runLast, reads)
		state.joinRun(state.runOutside, state.runOutsideLast, outside)
	}()
	for ancestor, ok := state.parent[pid]; ok; ancestor, ok = state.parent[ancestor] {
		if into, live := state.reads[ancestor]; live {
			merge(into, reads)
			if state.outside[ancestor] == nil {
				state.outside[ancestor] = map[string]*pathReads{}
			}
			merge(state.outside[ancestor], outside)
			return
		}
	}
}

// joinRun adds reads to a run's, run and last, but what the command or a process it started wrote before reading it:
// the run's own output, never an input.
//
// Mutates: run is the run's reads, which these join.
// Mutates: last is the run's latest read of each path, which these move on.
func (state *traceState) joinRun(run, last map[string]int, reads map[string]*pathReads) {
	for name, found := range reads {
		kinds := found.kinds
		if kinds&^readWrite != 0 &&
			!underAny(name, state.facts.caches) &&
			state.madeBy(state.command, name, 0, found.firstRead) {
			kinds &= readWrite
		}
		if kinds != 0 {
			run[name] |= kinds
			last[name] = max(last[name], found.lastRead)
		}
	}
}

func (state *traceState) settle(entries []journalEntry) Settlement {
	facts := state.facts
	var settlement Settlement
	products := map[string]string{}
	processes := map[int]journalEntry{}
	built := map[string]journalEntry{}
	for _, entry := range entries {
		switch entry.Event {
		case "process":
			processes[entry.Process] = entry
			if entry.Executable != "" {
				facts.executables[entry.Executable] = true
			}
		case "found", "built":
			products[entry.Directory] = entry.NameKey
		}
		if entry.Event == "built" {
			built[entry.Build] = entry
		}
	}
	if len(state.lost) > 0 {
		settlement.Reports = append(
			settlement.Reports,
			Report{Outcome: ReportLost, Reason: "the whole run can't be keyed: " + strings.Join(state.lost, "; ")},
		)
	}
	refuse := func(entry journalEntry, reason string) {
		settlement.Refused = append(settlement.Refused, fmt.Sprintf(
			"refused %s (name key %s): %s",
			entry.Name,
			entry.NameKey[:min(12, len(entry.NameKey))],
			reason,
		))
		settlement.Reports = append(
			settlement.Reports,
			Report{Name: entry.Name, NameKey: entry.NameKey, Outcome: ReportRefused, Reason: reason},
		)
		// Never placed: a pending product that can't be keyed leaves the cache.
		if under(entry.Directory, filepath.Join(facts.cache, "pending")) {
			// Ignored: a refused product left behind sits in this trace's own pending directory, which only this
			// trace's lookups read, and they have ended: it costs disk, never a key.
			os.RemoveAll(entry.Directory)
			// Ignored: as the product's directory above, its description is this trace's pending alone.
			os.Remove(entry.Directory + ".inputs")
			// Ignored: as the product's directory above, its lock is this trace's pending alone.
			os.Remove(entry.Directory + ".lock")
		}
	}
	// When each product this trace built ended its build: a read of it before then was its own build writing it.
	productEnds := map[string]int{}
	for id, entry := range built {
		if end, ended := state.endedAt[id]; ended {
			productEnds[entry.Directory] = end
		}
	}
	recipes := map[string]recipe{}
	settled := map[string]bool{}
	// keyed is each build that settled, by its id, with its product's name key: a test read set stands it in for its
	// window.
	keyed := map[string]string{}
	for _, id := range state.order {
		entry, ok := built[id]
		if !ok {
			continue
		}
		settled[id] = true
		if len(state.lost) > 0 {
			refuse(entry, "the whole run can't be keyed: "+strings.Join(state.lost, "; "))
			continue
		}
		if state.misowned[id] {
			refuse(entry, fmt.Sprintf(
				"a lost trace: its build's window opened for process %d, which its id names, and the trace placed its marker in another",
				state.windowOwner[id],
			))
			continue
		}
		reads, lastReads, window := state.ended[id], state.lastReads[id], BuildSuperset
		if entry.Lean {
			window = BuildLeanSuperset
			if !state.windowLate[id] {
				inside, last := state.windowSnapshot(id)
				var why string
				if reads, lastReads, why = state.leanReads(entry, inside, last, state.endedAt[id]); why != "" {
					refuse(entry, why)
					continue
				}
				window = BuildWindowed
			}
		}
		set, reason := state.measured(entry, reads, lastReads, products, productEnds, window == BuildWindowed)
		if reason == "" {
			reason = refusedHandedRead(entry, set, facts.home)
		}
		// The code a build ran: a windowed lean build's own when it's build_cache's or a lean caller's that names its
		// census (leanRecipeOf, leanRecipeTaken: #earlycut, #gr5y0yf item 1), every other build's process's binary
		// whole (decision 1). A lean caller naming no census keeps its window and the whole recipe (Node's reading 1).
		// A lean recipe is the caller's own, so recipes holds it by the caller as well as the binary: one process
		// settling two callers' builds keys each by its own package.
		own := processes[entry.Process]
		name := recipeName(own)
		leanRecipe := window == BuildWindowed && leanRecipeTaken(entry.LeanCaller)
		if leanRecipe {
			name = "lean " + cmp.Or(entry.LeanCaller, buildcachePackage) + " " + name
		}
		if reason == "" {
			if _, ok := recipes[name]; !ok {
				if leanRecipe {
					recipes[name] = leanRecipeFor(facts.root, entry.LeanCaller, own)
				} else {
					recipes[name] = recipeFor(facts.root, own)
				}
			}
			set.Entries, reason = withRecipe(set.Entries, recipes[name])
		}
		if reason != "" {
			refuse(entry, reason)
			continue
		}
		set.Trace, set.Lean = filepath.Base(facts.trace), leanRecipe
		settingsOverride = recipes[name].settings
		set, evaluated, product, recordUnionError := recordUnion(
			facts.root,
			facts.cache,
			entry.NameKey,
			entry.Name,
			set,
			func(
				key string,
			) string {
				return placeSettled(facts.cache, key, entry)
			},
		)
		settingsOverride = ""
		if recordUnionError != nil {
			refuse(entry, recordUnionError.Error())
			continue
		}
		products[product] = entry.NameKey
		keyed[id] = entry.NameKey
		line := fmt.Sprintf("settled %s %s: %d reads, %s", entry.Name, evaluated.key[:12], len(set.Entries), window)
		if set.Drift != nil {
			line += fmt.Sprintf(
				"; declared Files: %d reads undeclared, %d declared unread",
				set.Drift.Undeclared,
				set.Drift.Unread,
			)
		}
		settlement.Settled = append(settlement.Settled, line)
		settlement.Reports = append(settlement.Reports, Report{
			Name:    entry.Name,
			NameKey: entry.NameKey,
			Key:     evaluated.key,
			Outcome: ReportSettled,
			Reads:   len(set.Entries),
			Window:  window,
			Lean:    set.Lean,
		})
	}
	for id, entry := range built {
		if !settled[id] {
			refuse(entry, "a lost trace: its build's markers aren't in the trace")
		}
	}
	if nameKey := os.Getenv("ADAMIC_TRACE_TEST_KEY"); nameKey != "" {
		state.recordTestReads(&settlement, nameKey, processes, recipes, products, productEnds, keyed)
	}
	// What the run found already built, under its key in the cache: a test's products are these and the ones it
	// settled (Planner's step 5 proof on Home, Oct 11: a tree that took a test's products from the census lost every
	// one found). One this trace built itself is pending until it settles, and its settlement is its line.
	names, reported := map[string]string{}, map[string]bool{}
	for _, entry := range entries {
		if entry.Name != "" && entry.NameKey != "" {
			names[entry.NameKey] = entry.Name
		}
	}
	for _, entry := range entries {
		key := filepath.Base(entry.Directory)
		if entry.Event != "found" ||
			!isKey(key) ||
			!slices.Contains(facts.caches, filepath.Dir(entry.Directory)) ||
			reported[entry.NameKey+key] {
			continue
		}
		reported[entry.NameKey+key] = true
		settlement.Reports = append(settlement.Reports, Report{
			Name:    names[entry.NameKey],
			NameKey: entry.NameKey,
			Key:     key,
			Outcome: ReportFound,
			Lean:    leanSet(facts.cache, entry.NameKey, key),
		})
	}
	// Ignored: the trace's pending directory goes only when empty, and one a refused product still holds stays, costing
	// disk, never a key.
	os.Remove(filepath.Join(facts.cache, "pending", filepath.Base(facts.trace)))
	sort.Strings(settlement.Refused)
	return settlement
}

// measured is a build's reads as a read set, or the reason it can't be one. windowed is a lean build's own window
// (BuildWindowed): one whose key holds its modules (entry.Modules) holds their entries, as its declared files are its
// reads (leanReads), and a go request's there, whose plan runs go alone, is narrowed to them (#xywf356, plan 2(c)): a
// read of one of its module graph's go.mod and go.sum files stands as the module entries, and each source read in go's
// module cache is refused unless it is a module of its closure at its keyed version. Any other window, and one whose
// key holds go.mod and go.sum whole, keeps each read as content.
func (state *traceState) measured(
	entry journalEntry,
	reads, lastReads map[string]int,
	products map[string]string,
	productEnds map[string]int,
	windowed bool,
) (readSet, string) {
	facts := state.facts
	refused := map[string][]string{}
	entries := map[readEntry]bool{}
	modules, sums := false, false
	// graphFiles are the narrowed window's module graph files a read of stands as its module entries.
	graphFiles := map[string]bool{}
	declared := windowed && entry.Modules != nil
	// A go request's is build_cache's own lean build (goProduct): every other lean build has a caller of its own.
	narrowed := declared && entry.Modules.Closure != nil && entry.LeanCaller == ""
	if declared {
		valued, moduleEntriesError := moduleEntries(facts.root, *entry.Modules)
		if moduleEntriesError != nil {
			return readSet{}, "its modules can't be valued: " + moduleEntriesError.Error()
		}
		for _, module := range moduleReadEntries(valued) {
			entries[module] = true
		}
	}
	if narrowed {
		files, filesError := module_graph.Files(treeFiles(facts.root), entry.Modules.Work, entry.Modules.Module)
		if filesError != nil {
			return readSet{}, "its modules can't be valued: " + filesError.Error()
		}
		for _, file := range files {
			// go.work stays content, as the key's declared Files hold it.
			if path.Base(file) != "go.work" {
				graphFiles[file] = true
			}
		}
		// The entries hold each module's checksum lines, which vouch for its reads in go's module cache.
		sums = true
	}
	var treeReads []string
	for name, kinds := range reads {
		if kinds == readWrite && !underAny(name, facts.roots) {
			continue
		}
		for _, found := range facts.classify(name, kinds) {
			switch {
			case found.kind == "":
			case strings.HasPrefix(found.kind, refusal):
				refused[strings.TrimPrefix(
					found.kind,
					refusal,
				)] = append(refused[strings.TrimPrefix(found.kind, refusal)], found.detail)
			case found.kind == "module" && narrowed:
				outside := moduleOutsideClosure(facts.goModules, found.detail, entry.Modules.Closure)
				if outside != "" {
					refused["a module outside its build's closure"] = append(
						refused["a module outside its build's closure"],
						outside,
					)
				}
			case found.kind == "module":
				modules = true
			case found.kind == "content" && graphFiles[found.detail]:
				// One of the graph's go.mod and go.sum files, which the module entries above stand for.
			case found.kind == "product":
				if found.detail == entry.Directory {
					continue
				}
				// A product this trace built is an input only if its build had ended before this build read it: read
				// while it was still being built, it was its own build writing it, which a superset window (a sibling
				// in the same process) also holds, and two siblings holding each other would be a cycle no key can
				// value (Home's dry run, Oct 11: bridge-test-api and tsgo-asan.a, each refused for reading the other).
				if end, builtHere := productEnds[found.detail]; builtHere && lastReads[name] <= end {
					continue
				}
				nameKey, ok := products[found.detail]
				if !ok {
					refused["unknown product"] = append(refused["unknown product"], found.detail)
					continue
				}
				entries[readEntry{Kind: "product", Path: nameKey}] = true
			case found.kind == "go":
				entries[readEntry{Kind: "go", Path: "release"}] = true
			case found.kind == "system":
				// Valued by systemValue: a file dpkg installed, unchanged, by its package and version.
				entries[readEntry{Kind: "system", Path: found.detail}] = true
			default:
				entries[readEntry{Kind: found.kind, Path: found.detail}] = true
				if found.kind == "content" || found.kind == "listing" {
					treeReads = append(treeReads, found.detail)
				}
				if path.Base(found.detail) == "go.sum" {
					sums = true
				}
			}
		}
	}
	if modules && !sums {
		refused["module without go.sum"] = append(
			refused["module without go.sum"],
			"a module read, and no go.sum in what the build read",
		)
	}
	if len(refused) > 0 {
		var classes []string
		for class, paths := range refused {
			sort.Strings(paths)
			paths = slices.Compact(paths)
			shown := paths
			if len(shown) > 6 {
				shown = append(shown[:6:6], fmt.Sprintf("and %d more", len(paths)-6))
			}
			classes = append(classes, class+": "+strings.Join(shown, ", "))
		}
		sort.Strings(classes)
		return readSet{}, "it read what no key can name, " + strings.Join(classes, "; ")
	}
	set := readSet{}
	for entry := range entries {
		set.Entries = append(set.Entries, entry)
	}
	set.Drift = declaredDrift(entry.Declared, treeReads)
	return set, ""
}

// recordTestReads records the whole run's reads as the test read set under nameKey, the name key Loom's tree builder
// names in ADAMIC_TRACE_TEST_KEY (#sfqdxvy), and gives settlement its line, and its report line when it's recorded:
// outcome readSet, the name key and the marker's key, which Loom keeps to vouch with this set and no other. A product
// test that only finds products another test built has no build, so no product's set holds the reads that decided the
// names it asked for; this set does: what the command and every process it started read, keying aside and not what the
// run wrote before reading it (snapshot), classed and keyed as a product's set is, with the recipe of the processes
// that journaled. A build's own reads aren't the test's: each build that settled (keyed) stands in for its window by
// its product's key (#mmpt615). Recorded by recordUnion beside a marker product under its key, so cmd/find finds it
// exactly when every value the run read is what it was. Only a run that can stand for the test's next run is recorded:
// nothing lost, the command exited 0, and every process that journaled ran one recipe; any other records nothing, and
// its test runs.
//
// Mutates: settlement is the run's settlement, whose test read set line this gives.
// Mutates: recipes is the run's recipes by binary, which this adds the test's to when no build of the run keyed it.
func (state *traceState) recordTestReads(
	settlement *Settlement,
	nameKey string,
	processes map[int]journalEntry,
	recipes map[string]recipe,
	products map[string]string,
	productEnds map[string]int,
	keyed map[string]string,
) {
	settlement.TestReads = state.testReads(settlement, nameKey, processes, recipes, products, productEnds, keyed)
}

// testReads is recordTestReads' line, after recording the set and its report line when it can.
//
// Mutates: settlement is the run's settlement, whose report this gives the set's line.
// Mutates: recipes is the run's recipes by binary, which this adds the test's to when no build of the run keyed it.
func (state *traceState) testReads(
	settlement *Settlement,
	nameKey string,
	processes map[int]journalEntry,
	recipes map[string]recipe,
	products map[string]string,
	productEnds map[string]int,
	keyed map[string]string,
) string {
	facts := state.facts
	none := func(why string) string { return "no test read set: " + why }
	switch {
	case !nameKeyPattern.MatchString(nameKey):
		return none(fmt.Sprintf("ADAMIC_TRACE_TEST_KEY %q isn't a name key (64 lowercase hex digits)", nameKey))
	case len(state.lost) > 0:
		return none("the whole run can't be keyed: " + strings.Join(state.lost, "; "))
	case state.commandStatus != 0:
		return none(fmt.Sprintf(
			"the command didn't exit 0 (%d), and a failing run isn't the run a skip would stand in for",
			state.commandStatus,
		))
	case state.runReads == nil:
		return none("the command's exit isn't in the trace")
	}
	name := ""
	for _, pid := range slices.Sorted(maps.Keys(processes)) {
		switch own := recipeName(processes[pid]); {
		case name == "":
			name = own
		case own != name:
			return none("its processes ran different binaries, " + name + " and " + own)
		}
	}
	if name == "" {
		return none("no process of the run keyed a product, so no recipe names the code it ran")
	}
	if _, ok := recipes[name]; !ok {
		for _, process := range processes {
			recipes[name] = recipeFor(facts.root, process)
			break
		}
	}
	// The run's reads outside every build window, and a window's reads only when its build didn't settle, since then no
	// key stands for them (#mmpt615, Node's ruling).
	reads, last := maps.Clone(state.runOutside), maps.Clone(state.runOutsideLast)
	for id, window := range state.windows {
		if _, settled := keyed[id]; !settled {
			state.joinRun(reads, last, window)
		}
	}
	set, reason := state.measured(
		journalEntry{Name: TestReadSetName, NameKey: nameKey},
		reads,
		last,
		products,
		productEnds,
		false,
	)
	if reason == "" {
		// Every product the run used is named by its key: one it found, as the run read it, and one it built, for the
		// window the set leaves out. Its key, never its bytes: a window holds every read its owner's process made while
		// it was open, a parallel subtest's too, and the product's set is a superset of them, so only its key moves
		// with each file any of them read (Node's guard on #mmpt615: keys complete before minimal).
		for index := range set.Entries {
			if set.Entries[index].Kind == "product" {
				set.Entries[index].Kind = productKeyKind
			}
		}
		for _, built := range keyed {
			set.Entries = append(set.Entries, readEntry{Kind: productKeyKind, Path: built})
		}
		set.Entries, reason = withRecipe(set.Entries, recipes[name])
	}
	if reason != "" {
		return none(reason)
	}
	set.Trace = filepath.Base(facts.trace)
	settingsOverride = recipes[name].settings
	set, evaluated, _, recordUnionError := recordUnion(facts.root, facts.cache, nameKey, TestReadSetName, set, func(
		key string,
	) string {
		return placeTestMarker(facts.cache, key, nameKey)
	})
	settingsOverride = ""
	if recordUnionError != nil {
		return none(recordUnionError.Error())
	}
	settlement.Reports = append(settlement.Reports, Report{
		Name:    TestReadSetName,
		NameKey: nameKey,
		Key:     evaluated.key,
		Outcome: ReportReadSet,
		Reads:   len(set.Entries),
	})
	return fmt.Sprintf("test read set %s: %d reads", evaluated.key[:12], len(set.Entries))
}
