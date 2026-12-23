package ir

// FileStatus is fileStatus(Path) from 'adamic:file-system/File': { outcome: 'Success', type, size, symbolicLink }, the type
// and size of what Path names, a symbolic link followed, and whether Path is itself one, or
// { outcome: 'Failure', message }.
type FileStatus struct{ Path Expression }

func (FileStatus) Type() Type { return Object }

func (FileStatus) node() {}
