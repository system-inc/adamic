package gate

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
)

// Status is what the change did to one path, as git diff's status letter says it.
type Status string

// The statuses a diff of two commits holds.
const (
	// StatusAdded is a path the candidate adds, git's A.
	StatusAdded Status = "Added"
	// StatusCopied is a path the candidate adds as a copy of one the base holds, which stays, git's C.
	StatusCopied Status = "Copied"
	// StatusDeleted is a path the candidate takes away, git's D.
	StatusDeleted Status = "Deleted"
	// StatusModified is a path whose content or mode the candidate changes, git's M.
	StatusModified Status = "Modified"
	// StatusRenamed is a path the candidate moves, its content kept or changed, git's R.
	StatusRenamed Status = "Renamed"
	// StatusTypeChanged is a path whose kind the candidate changes, a file becoming a symbolic link or the reverse,
	// git's T.
	StatusTypeChanged Status = "TypeChanged"
)

// statusLetters is each Status by the letter git diff --raw prints for it.
var statusLetters = map[byte]Status{
	'A': StatusAdded,
	'C': StatusCopied,
	'D': StatusDeleted,
	'M': StatusModified,
	'R': StatusRenamed,
	'T': StatusTypeChanged,
}

// ChangedPath is one entry of the change's diff, base...candidate with renames paired: its status, the path it left
// at the base and the path it holds at the candidate, each "" where it has none, and the mode and blob it has at the
// candidate.
type ChangedPath struct {
	Status        Status
	BasePath      string
	CandidatePath string
	CandidateMode string
	CandidateBlob string
}

// Deleted says the change took the entry's base path away: deleted, or the old side of a rename. A copy's source
// stays.
func (changed ChangedPath) Deleted() bool {
	return changed.Status == StatusDeleted || changed.Status == StatusRenamed
}

// ReadChangedPaths is the change's diff from the merge base of base and candidate to candidate, with renames paired,
// as git diff --raw -M prints it. The rename limit is lifted (-l0): past it git gives up pairing files whose content
// changed and lists them as deleted and added, which read zero's 57 folder moves as packages deleted.
func ReadChangedPaths(git renames.Git, base string, candidate string) ([]ChangedPath, error) {
	for _, revision := range []string{base, candidate} {
		if strings.HasPrefix(revision, "-") {
			return nil, fmt.Errorf("%q is no revision: it would read as an option", revision)
		}
	}
	output, diffError := git(nil, "diff", "--raw", "-z", "-M", "-l0", "--no-abbrev", base+"..."+candidate, "--")
	if diffError != nil {
		return nil, diffError
	}
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	var changes []ChangedPath
	for index := 0; index < len(fields); {
		if fields[index] == "" {
			index++
			continue
		}
		// `:<base mode> <candidate mode> <base blob> <candidate blob> <status>`, then one path, or two for a rename or
		// a copy.
		header := strings.Fields(strings.TrimPrefix(fields[index], ":"))
		if len(header) != 5 || header[4] == "" {
			return nil, fmt.Errorf("git diff printed %q, not a raw entry", fields[index])
		}
		status, isStatus := statusLetters[header[4][0]]
		if !isStatus {
			return nil, fmt.Errorf(
				"git diff's entry %q has the status %c, which a diff of two commits never holds",
				fields[index],
				header[4][0],
			)
		}
		changed := ChangedPath{Status: status, CandidateMode: header[1], CandidateBlob: header[3]}
		paths := 1
		if status == StatusRenamed || status == StatusCopied {
			paths = 2
		}
		if index+paths >= len(fields) {
			return nil, fmt.Errorf("git diff's entry %q names no path", fields[index])
		}
		switch status {
		case StatusAdded:
			changed.CandidatePath = fields[index+1]
		case StatusDeleted:
			changed.BasePath = fields[index+1]
		case StatusModified, StatusTypeChanged:
			changed.BasePath, changed.CandidatePath = fields[index+1], fields[index+1]
		case StatusRenamed, StatusCopied:
			changed.BasePath, changed.CandidatePath = fields[index+1], fields[index+2]
		}
		changes = append(changes, changed)
		index += 1 + paths
	}
	return changes, nil
}

// ReadBlobs is each blob's bytes by its name, read through one git cat-file --batch.
func ReadBlobs(git renames.Git, names []string) (map[string][]byte, error) {
	contents := map[string][]byte{}
	if len(names) == 0 {
		return contents, nil
	}
	output, catError := git([]byte(strings.Join(names, "\n")+"\n"), "cat-file", "--batch")
	if catError != nil {
		return nil, catError
	}
	for len(output) > 0 {
		// `<name> <type> <size>\n<contents>\n`, or `<name> missing\n` for an object the repository lacks.
		header, rest, found := bytes.Cut(output, []byte("\n"))
		words := strings.Fields(string(header))
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git cat-file printed %q, not an object's header; the history isn't whole", header)
		}
		size, sizeError := strconv.Atoi(words[2])
		if sizeError != nil || size < 0 || size+1 > len(rest) {
			return nil, fmt.Errorf("git cat-file printed %q, whose size its output doesn't hold", header)
		}
		contents[words[0]] = rest[:size]
		output = rest[size+1:]
	}
	return contents, nil
}
