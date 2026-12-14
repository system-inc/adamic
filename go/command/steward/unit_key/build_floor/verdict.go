package build_floor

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
// shadows, its flags, and the files the verdict read that its key doesn't (a script it runs), which a caller that
// compares a change against its base reads, so a change to one is compared, never cleared: the verdict could turn on
// it.
type Verdict struct {
	Wide []Site `json:"wide"`
	// Shadowed are the sites that would key the unit wide which the baseline holds: said, keying nothing.
	Shadowed []Site        `json:"shadowed"`
	Flags    []FlagReading `json:"flags"`
	Read     []string      `json:"read"`
}
