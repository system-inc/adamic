package ir

// ReadDirectory is readDirectory(Path) from 'adamic:file-system/File': { kind: 'Ok', names }, the names as Node's
// readdirSync gives them on the same machine (sorted by their bytes, without . and ..), or
// { kind: 'Error', message }.
type ReadDirectory struct{ Path Expression }

func (ReadDirectory) Type() Type { return Object }

func (ReadDirectory) node() {}
