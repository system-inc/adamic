package ir

// ReadDirectory is readDirectory(Path) from 'adamic:file-system/File': { outcome: 'Success', names }, the names
// as Node's readdirSync gives them on the same machine (sorted by their bytes, without . and ..), or
// { outcome: 'Failure', message }.
type ReadDirectory struct{ Path Expression }

func (ReadDirectory) Type() Type { return Object }

func (ReadDirectory) node() {}
