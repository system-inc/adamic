package plan

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/command/steward/renames"
)

// changedPath is one entry of the change's diff, base...candidate with renames paired: its status letter (A, C, D,
// M, R or T), the path it left at the base and the path it holds at the candidate, each "" where it has none, and
// the mode and blob it has at the candidate.
type changedPath struct {
	status        byte
	basePath      string
	candidatePath string
	candidateMode string
	candidateBlob string
}

// deleted says the change took the entry's base path away: deleted, or the old side of a rename. A copy's source
// stays.
func (changed changedPath) deleted() bool {
	return changed.status == 'D' || changed.status == 'R'
}

// readChanges is the change's diff from the merge base of base and candidate to candidate, with renames paired, as
// git diff --raw -M prints it. The rename limit is lifted (-l0): past it git gives up pairing files whose content
// changed and lists them as deleted and added, which read zero's 57 folder moves as packages deleted.
func readChanges(git renames.Git, base string, candidate string) ([]changedPath, error) {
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
	var changes []changedPath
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
		changed := changedPath{status: header[4][0], candidateMode: header[1], candidateBlob: header[3]}
		paths := 1
		if changed.status == 'R' || changed.status == 'C' {
			paths = 2
		}
		if index+paths >= len(fields) {
			return nil, fmt.Errorf("git diff's entry %q names no path", fields[index])
		}
		switch changed.status {
		case 'A':
			changed.candidatePath = fields[index+1]
		case 'D':
			changed.basePath = fields[index+1]
		case 'M', 'T':
			changed.basePath, changed.candidatePath = fields[index+1], fields[index+1]
		case 'R', 'C':
			changed.basePath, changed.candidatePath = fields[index+1], fields[index+2]
		default:
			return nil, fmt.Errorf(
				"git diff's entry %q has the status %c, which a diff of two commits never holds",
				fields[index],
				changed.status,
			)
		}
		changes = append(changes, changed)
		index += 1 + paths
	}
	return changes, nil
}

// readBlobs is each blob's bytes by its name, read through one git cat-file --batch.
func readBlobs(git renames.Git, names []string) (map[string][]byte, error) {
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
