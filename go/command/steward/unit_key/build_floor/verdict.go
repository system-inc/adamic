package build_floor

import "github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"

// A JudgedSite is a scaffold: a walked site, where it is and why it would key the unit wide, "" when it's covered.
type JudgedSite struct {
	Site   build_sites.Site
	File   string
	Why    string
	Listed string
}

// A FlagReading is a go flag that replaces what is built (-overlay, -modfile), listed with whether its file sits in the
// unit's key: a flag naming a file outside it is a site of its own.
type FlagReading struct {
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Flag    string `json:"flag"`
	Value   string `json:"value"`
	// InKey is "yes", "no", or why it can't be said.
	InKey string `json:"inKey"`
}

// A Verdict is one unit's: the sites that key it wide, none when its key holds what it builds, the sites the baseline
// shadows and holds, its flags, and the files the verdict read that its key doesn't (a script it runs), which a
// caller that compares a change against its base reads, so a change to one is compared, never cleared: the verdict
// could turn on it.
type Verdict struct {
	Wide []Site `json:"wide"`
	// Shadowed are the sites that would key the unit wide which the baseline holds: said, keying nothing.
	Shadowed []Site `json:"shadowed"`
	// Held are the product input sites the floor can't read which the baseline holds in its productInputSites: they
	// key nothing, and a unit with any reuses no verdict, since an input it can't read may be a read its key doesn't
	// hold, until a whole traced run of it reads nothing outside its key.
	Held  []Site        `json:"held"`
	Flags []FlagReading `json:"flags"`
	Read  []string      `json:"read"`
	// RunsGo are the sites where the unit's tests build or run go at run time with modules its key's entries may not
	// hold: a go command the floor can't place or that names no package, a build of a package the key doesn't hold, a
	// build whose package imports a module outside the checkout that the unit's closure may not reach. Every one of
	// them, wide, shadowed or covered, says so; a caller that keys the unit's modules by entries holds them whole for
	// a unit that has one.
	RunsGo []Site `json:"runsGo"`
	// Every is a scaffold: each site the unit's closure holds, as walked, with its judgment.
	Every []JudgedSite `json:"-"`
}
