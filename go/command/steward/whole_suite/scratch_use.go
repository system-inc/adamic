package whole_suite

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// freeRoom is the free room of one filesystem: its free inodes, with counted false for a filesystem that counts none,
// as btrfs doesn't, and its free bytes, as a user who isn't root may take them.
type freeRoom struct {
	inodes  uint64
	counted bool
	bytes   uint64
}

// freeRoomOf is the free room of the filesystem path is on.
func freeRoomOf(path string) (freeRoom, error) {
	var filesystem syscall.Statfs_t
	if statError := syscall.Statfs(path, &filesystem); statError != nil {
		return freeRoom{}, statError
	}
	// A block's size is an int64 on linux and a uint32 on darwin, and never negative.
	return freeRoom{
		inodes:  filesystem.Ffree,
		counted: filesystem.Files != 0,
		bytes:   filesystem.Bavail * uint64(filesystem.Bsize),
	}, nil
}

// mountInfoPath is where linux lists every mount the process sees.
const mountInfoPath = "/proc/self/mountinfo"

// mountOf is the mount point of the filesystem path is on, for a line a person reads: the longest mount point
// mountInfoPath lists that path, its links resolved, sits under, and path itself when that can't be read, as on darwin.
func mountOf(path string) string {
	resolved, resolveError := filepath.EvalSymlinks(path)
	if resolveError != nil {
		return path
	}
	file, openError := os.Open(mountInfoPath)
	if openError != nil {
		return path
	}
	// Ignored: a file only read is closed with nothing to lose.
	defer func() { _ = file.Close() }()
	mount := ""
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		// The fifth field is the mount point, its spaces and other odd bytes written as octal escapes.
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		point := unescapedMount(fields[4])
		if (resolved == point || strings.HasPrefix(resolved, strings.TrimSuffix(point, "/")+"/")) &&
			len(point) > len(mount) {
			mount = point
		}
	}
	if scanner.Err() != nil || mount == "" {
		return path
	}
	return mount
}

// unescapedMount is a mountinfo field with each `\ooo` octal escape written as its byte.
func unescapedMount(field string) string {
	var unescaped strings.Builder
	for index := 0; index < len(field); index++ {
		if field[index] == '\\' && index+3 < len(field) {
			if value, parseError := strconv.ParseUint(field[index+1:index+4], 8, 8); parseError == nil {
				unescaped.WriteByte(byte(value))
				index += 3
				continue
			}
		}
		unescaped.WriteByte(field[index])
	}
	return unescaped.String()
}

// scratchSampleInterval is how often a scratch's filesystem is read while a step runs, a statfs each time.
const scratchSampleInterval = 5 * time.Second

// scratchUse watches the free room of the filesystem a step's scratch is on, from the step's start to its end,
// sampling it every scratchSampleInterval so the least it held while the step ran is known too. Every real run then
// says what the whole suite takes, the figure Box's floors are tightened from.
type scratchUse struct {
	path    string
	start   freeRoom
	mutex   sync.Mutex
	least   freeRoom
	stop    chan struct{}
	stopped sync.WaitGroup
}

// watchScratch starts watching the filesystem path is on.
func watchScratch(path string) (*scratchUse, error) {
	start, roomError := freeRoomOf(path)
	if roomError != nil {
		return nil, roomError
	}
	use := &scratchUse{path: path, start: start, least: start, stop: make(chan struct{})}
	use.stopped.Go(func() {
		ticker := time.NewTicker(scratchSampleInterval)
		defer ticker.Stop()
		for {
			select {
			case <-use.stop:
				return
			case <-ticker.C:
				// Ignored: a sample that can't be read keeps nothing, and the end's own read says its failure.
				_, _ = use.sample()
			}
		}
	})
	return use, nil
}

// sample reads the filesystem's free room once and keeps the least of each figure seen, answering what it read. A read
// that fails keeps nothing, since a sample only narrows what the start and the end say.
func (use *scratchUse) sample() (freeRoom, error) {
	room, roomError := freeRoomOf(use.path)
	if roomError != nil {
		return freeRoom{}, roomError
	}
	use.mutex.Lock()
	defer use.mutex.Unlock()
	use.least.inodes = min(use.least.inodes, room.inodes)
	use.least.bytes = min(use.least.bytes, room.bytes)
	return room, nil
}

// say stops the watch, reads the filesystem's free room a last time, and writes one line on stepName's output: what
// the step used from its start to its end, on which mount, what was left, and the least left while it ran.
func (use *scratchUse) say(stepContext *steward.Context, stepName string) {
	close(use.stop)
	use.stopped.Wait()
	end, roomError := use.sample()
	if roomError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: the scratch's room at its end can't be read: %v\n", stepName,
			roomError)
		return
	}
	// The difference is signed: a filesystem others share may have more free at the end than at the start.
	usedInodes := int64(use.start.inodes) - int64(end.inodes)
	usedBytes := int64(use.start.bytes) - int64(end.bytes)
	inodes := fmt.Sprintf("%d inodes", usedInodes)
	left := fmt.Sprintf("%d inodes and %s", end.inodes, gibibytes(end.bytes))
	least := fmt.Sprintf("%d inodes and %s", use.least.inodes, gibibytes(use.least.bytes))
	if !end.counted {
		inodes, left, least = "inodes uncounted", gibibytes(end.bytes), gibibytes(use.least.bytes)
	}
	// Ignored: as above.
	fmt.Fprintf(stepContext.StandardOutput, "%s: scratch used %s and %.1f GiB on %s, %s left, the least left "+
		"while it ran %s\n", stepName, inodes, float64(usedBytes)/(1<<30), mountOf(use.path), left, least)
}
