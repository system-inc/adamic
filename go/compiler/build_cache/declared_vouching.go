package build_cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// declaredVouching is the text of a product's declared, tracked inputs, read once and only when a token needs it.
type declaredVouching struct {
	files []string
	once  sync.Once
	texts [][]byte
	// tokens is every whole path token of texts: each maximal run of path bytes and separators.
	tokens map[string]bool
}

// holds says whether token occurs as a whole token (the same token, not a prefix of a longer path nor a part of one) in
// a tracked file among the declared inputs, and names no build cache or product directory.
func (vouching *declaredVouching) holds(token string, places []place) bool {
	for _, place := range places {
		if (place.name == "the build cache" || place.name == "a product directory") && containsPath(token, place.path) {
			return false
		}
	}
	vouching.once.Do(func() {
		root, repositoryRootError := repositoryRoot()
		if repositoryRootError != nil {
			return
		}
		declared := make([]string, 0, len(vouching.files))
		for _, name := range vouching.files {
			declared = append(declared, filepath.Join(root, name))
		}
		askDirty(root, declared)
		for _, start := range declared {
			// Ignored: the walk answers every error, a path it can't read included, with nil or SkipDir, so WalkDir has
			// none to return, and an unreadable declared file is one that vouches for nothing.
			filepath.WalkDir(start, func(file string, entry fs.DirEntry, pathError error) error {
				if pathError != nil {
					return nil
				}
				if entry.IsDir() {
					if file != start && !Tracked(root, file, true) {
						return filepath.SkipDir
					}
					askInside(file)
					return nil
				}
				if entry.Type().IsRegular() && Tracked(root, file, false) {
					if content, readError := os.ReadFile(file); readError == nil {
						vouching.texts = append(vouching.texts, content)
					}
				}
				return nil
			})
		}
		vouching.tokens = map[string]bool{}
		for _, text := range vouching.texts {
			for start := 0; start < len(text); {
				if !pathByte(text[start]) && text[start] != '/' {
					start++
					continue
				}
				end := start
				for end < len(text) && (pathByte(text[end]) || text[end] == '/') {
					end++
				}
				vouching.tokens[string(text[start:end])] = true
				start = end
			}
		}
	})
	// A token of path bytes and separators alone stands whole in a text exactly when it is one of the text's maximal
	// runs of them: looked up, once the texts are read (json's pinned corpus, landable-14b's tree, Oct 11: every token
	// its product holds scanned against 819 declared files ran past go test's 10 minutes). Any other token is looked
	// for.
	if !strings.ContainsFunc(
		token,
		func(character rune) bool { return character >= 0x80 || !pathByte(byte(character)) && character != '/' },
	) {
		return vouching.tokens[token]
	}
	vouchingScans.Add(1)
	for _, text := range vouching.texts {
		for _, found := range pathTokens(string(text), token, false) {
			if found == token {
				return true
			}
		}
	}
	return false
}
