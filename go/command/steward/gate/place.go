package gate

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Roots are every spelling of the tree at root a tool may print: as given, then with its links resolved when that
// differs, since a Mac's temporary directory is /var and /private/var at once.
func Roots(root string) []string {
	roots := []string{root}
	if resolved, resolveError := filepath.EvalSymlinks(root); resolveError == nil && resolved != root {
		roots = append(roots, resolved)
	}
	return roots
}

// Place reads position, `<file>:<line>:<column>` as go printed it, as a place in the tree at roots[0], each of roots a
// spelling of the tree's directory (Roots): its file relative to the tree, slash-separated, its line and its column. A
// file under the tree by either spelling, or relative to it as go prints a package it ran in, is the tree's; any other
// is read by its longest tail that names a file of the tree, since go replays a cached vet's output with the paths of
// the run that made it, another checkout's on a box whose build cache is shared (J-wxqxnre on Golem), and -trimpath
// names a file by its module's path. placed is false for a position that isn't one, or names no file of the tree.
func Place(position string, roots []string) (file string, line uint64, column uint64, placed bool) {
	rest, columnText, foundColumn := cutLast(position, ":")
	named, lineText, foundLine := cutLast(rest, ":")
	line, lineError := strconv.ParseUint(lineText, 10, 64)
	column, columnError := strconv.ParseUint(columnText, 10, 64)
	if !foundColumn || !foundLine || lineError != nil || columnError != nil || line == 0 || named == "" {
		return "", 0, 0, false
	}
	named = filepath.ToSlash(named)
	if path.IsAbs(named) {
		for _, root := range roots {
			prefix := filepath.ToSlash(root) + "/"
			if strings.HasPrefix(named, prefix) && isTreeFile(roots[0], strings.TrimPrefix(named, prefix)) {
				return strings.TrimPrefix(named, prefix), line, column, true
			}
		}
	} else if relative := path.Clean(named); isTreeFile(roots[0], relative) {
		return relative, line, column, true
	}
	parts := strings.Split(strings.Trim(named, "/"), "/")
	for start := 1; start < len(parts); start++ {
		if tail := strings.Join(parts[start:], "/"); isTreeFile(roots[0], tail) {
			return tail, line, column, true
		}
	}
	return "", 0, 0, false
}

// cutLast is text around the last separator in it, and whether there was one.
func cutLast(text string, separator string) (before string, after string, found bool) {
	index := strings.LastIndex(text, separator)
	if index < 0 {
		return text, "", false
	}
	return text[:index], text[index+len(separator):], true
}

// isTreeFile is whether relative, slash-separated, names a regular file inside the tree at root.
func isTreeFile(root string, relative string) bool {
	if relative == "" || relative == "." || relative == ".." || strings.HasPrefix(relative, "../") ||
		path.IsAbs(relative) {
		return false
	}
	information, statError := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
	return statError == nil && information.Mode().IsRegular()
}
