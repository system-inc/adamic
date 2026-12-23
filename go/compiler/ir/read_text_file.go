package ir

// ReadTextFile is File.readText(Path) from 'adamic:file-system/File': the file's bytes decoded as UTF-8 the way
// Node's readFileSync(path, 'utf8') decodes them, in { outcome: 'Success', text }, or what went wrong in
// { outcome: 'Failure', message }, a message in Adamic's own words.
type ReadTextFile struct{ Path Expression }

func (ReadTextFile) Type() Type { return Object }

func (ReadTextFile) node() {}
