package lower

func init() {
	RegisterNodeLibraryMembers(
		"node:fs.symlinkSync",
		"node:fs.readdirSync",
		"node:fs.realpathSync",
		"node:fs.native",
		"node:fs.StatsBase.isBlockDevice",
		"node:fs.StatsBase.isCharacterDevice",
		"node:fs.StatsBase.isFIFO",
		"node:fs.StatsBase.isSocket",
		"node:fs.Dirent.isBlockDevice",
		"node:fs.Dirent.isCharacterDevice",
		"node:fs.Dirent.isFIFO",
		"node:fs.Dirent.isSocket",
		"node:fs.Dirent.name",
		"node:fs.Dirent.isFile",
		"node:fs.Dirent.isDirectory",
		"node:fs.Dirent.isSymbolicLink",
		"node:path.resolve",
		"node:path.dirname",
		"node:path.join",
		"node:path.relative",
		"node:path.basename",
	)
}
