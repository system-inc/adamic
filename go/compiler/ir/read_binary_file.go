package ir

// ReadBinaryFile is File.readBytes(Path) from 'adamic:file-system/File': the file's bytes untouched, a Uint8Array, in
// { outcome: 'Success', bytes }, or what went wrong in { outcome: 'Failure', message }, a message in Adamic's own
// words, the same as ReadTextFile's.
type ReadBinaryFile struct{ Path Expression }

func (ReadBinaryFile) Type() Type { return Object }

func (ReadBinaryFile) node() {}
