package whole_run_paths

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// lastComma is a comma after an array's or an object's last member, which cohere writes and json can't read.
var lastComma = regexp.MustCompile(`,(\s*[\]}])`)

// The members of ListPath's object this package reads. Every other is the steward's own, and passed over.
const (
	pathsMember      = "wholeRunPaths"
	neverJudgeMember = "neverJudge"
)

// entryForm is what an entry of a list is: a path that may be a folder's, a file's path, the ending of a file's name,
// or a folder's name.
type entryForm int

const (
	wholePath entryForm = iota
	filePath
	nameEnding
	folderName
)

// Listed is the list content holds, content being ListPath's. The file is laid out as cohere writes it: a comma may
// follow the last member, and a comment has its line to itself. Anything else json can't read is an error, and so are a
// member said twice, a list of paths that names nothing, a kind neverJudge doesn't have, a listed folder it would leave
// nothing of and an entry off its form (entryRefusal). An error is no list, never a shorter one: read with a mistake
// passed over, a file that judges could be left out of every key while Loom, which refuses the same file, still counts
// it.
func Listed(content []byte) (List, error) {
	list, formError := listOf(content)
	if formError != nil {
		return List{}, fmt.Errorf("%s: %w", ListPath, formError)
	}
	return list, nil
}

// listOf is Listed without the file's name before its error.
func listOf(content []byte) (List, error) {
	var lines []string
	for line := range strings.SplitSeq(string(content), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines = append(lines, line)
		}
	}
	plain := lastComma.ReplaceAllString(strings.Join(lines, "\n"), "$1")
	file, fileError := members([]byte(plain))
	if fileError != nil {
		return List{}, fileError
	}
	paths, pathsError := entriesOf(file, pathsMember, wholePath)
	if pathsError != nil {
		return List{}, pathsError
	}
	if len(paths) == 0 {
		return List{}, errors.New("it names no path in " + pathsMember)
	}
	list := List{Paths: paths}
	written, isWritten := file[neverJudgeMember]
	if !isWritten {
		return list, nil
	}
	kinds, kindsError := members(written)
	if kindsError != nil {
		return List{}, fmt.Errorf("%s: %w", neverJudgeMember, kindsError)
	}
	for _, kind := range []struct {
		name string
		form entryForm
		held *[]string
	}{
		{"files", filePath, &list.NeverJudge.Files},
		{"endings", nameEnding, &list.NeverJudge.Endings},
		{"folders", folderName, &list.NeverJudge.Folders},
	} {
		entries, entriesError := entriesOf(kinds, kind.name, kind.form)
		if entriesError != nil {
			return List{}, fmt.Errorf("%s: %w", neverJudgeMember, entriesError)
		}
		*kind.held = entries
		delete(kinds, kind.name)
	}
	for name := range kinds {
		return List{}, fmt.Errorf("%s holds %q, and its kinds are files, endings and folders", neverJudgeMember, name)
	}
	for _, entry := range list.Paths {
		if strings.HasSuffix(entry, "/") && list.NeverJudge.Names(entry) {
			return List{}, fmt.Errorf("%s leaves nothing of the folder %q that %s lists", neverJudgeMember, entry,
				pathsMember)
		}
	}
	return list, nil
}

// members are the object content holds, each member as it is written. One said twice is an error, since json keeps the
// last of two and says nothing.
func members(content []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	if opening, openError := decoder.Token(); openError != nil {
		return nil, openError
	} else if opening != json.Delim('{') {
		return nil, fmt.Errorf("it opens with %v and isn't an object", opening)
	}
	held := map[string]json.RawMessage{}
	for decoder.More() {
		token, nameError := decoder.Token()
		if nameError != nil {
			return nil, nameError
		}
		name, isName := token.(string)
		if !isName {
			return nil, fmt.Errorf("it holds %v where a member's name belongs", token)
		}
		if _, isHeld := held[name]; isHeld {
			return nil, fmt.Errorf("it says %q twice", name)
		}
		var value json.RawMessage
		if valueError := decoder.Decode(&value); valueError != nil {
			return nil, valueError
		}
		held[name] = value
	}
	if _, closeError := decoder.Token(); closeError != nil {
		return nil, closeError
	}
	if _, endError := decoder.Token(); !errors.Is(endError, io.EOF) {
		return nil, errors.New("it holds more after its object")
	}
	return held, nil
}

// entriesOf are the entries of the list held names name, each on form, none when it has no such member.
func entriesOf(held map[string]json.RawMessage, name string, form entryForm) ([]string, error) {
	written, isWritten := held[name]
	if !isWritten {
		return nil, nil
	}
	var entries []*string
	if decodeError := json.Unmarshal(written, &entries); decodeError != nil {
		return nil, fmt.Errorf("%s: %w", name, decodeError)
	}
	if entries == nil {
		return nil, errors.New(name + " is null and not a list")
	}
	read := []string{}
	for index, entry := range entries {
		if entry == nil {
			return nil, fmt.Errorf("%s: entry %d is null", name, index+1)
		}
		if refusal := entryRefusal(*entry, form); refusal != "" {
			return nil, fmt.Errorf("%s: %q %s", name, *entry, refusal)
		}
		read = append(read, *entry)
	}
	return read, nil
}

// entryRefusal is why entry is off form, "" when it is on it. No entry is a pattern, and each part of a path is a name.
// An entry off its form would name nothing in silence, or more than it says.
func entryRefusal(entry string, form entryForm) string {
	if entry == "" {
		return "is empty"
	}
	if strings.ContainsAny(entry, `*?[\`) {
		return "is a pattern or holds a backslash, and an entry is neither"
	}
	parts := strings.Split(entry, "/")
	if form == wholePath && len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if form != wholePath && form != filePath && len(parts) > 1 {
		return "holds a slash, and it is one name"
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "has an empty, `.` or `..` part"
		}
	}
	return ""
}
