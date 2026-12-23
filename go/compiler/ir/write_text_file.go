package ir

// WriteTextFile is writeTextFile(Path, Text) from 'adamic:file-system/File': the file made or emptied, then Text
// written as UTF-8 the way Node's writeFileSync(path, text) writes it (a lone surrogate as U+FFFD),
// in { outcome: 'Success' }, or what went wrong in { outcome: 'Failure', message }.
type WriteTextFile struct{ Path, Text Expression }

func (WriteTextFile) Type() Type { return Object }

func (WriteTextFile) node() {}
