package plan

// FastChecked is what Plan's checks found at the census door (FastCheck).
type FastChecked struct {
	// Reds are each red finding as one line, its check's name, then the finding as Plan's log says it (findingLine):
	// "coverage: stray.txt: no package and no rule covers it (Uncovered)".
	Reds []string
	// Unrun is why each check that couldn't run didn't, in Plan's words, none when every check ran.
	Unrun []string
	// Seconds are how long each check that was run took, by its name, to the thousandth.
	Seconds map[string]float64
}

// Refusal is Plan's refusal when a check couldn't run (judgedInPart), "" when every check ran.
func (checked FastChecked) Refusal() string {
	if len(checked.Unrun) == 0 {
		return ""
	}
	return judgedInPart(checked.Unrun)
}
