import sys
d = sys.argv[1] + '/'
def edit(f, *pairs):
    t = open(d + f).read()
    for a, b in pairs:
        assert t.count(a) == 1, (f, a, t.count(a)); t = t.replace(a, b)
    open(d + f, 'w').write(t)
edit('job.go', ("	// GoCache is go's build cache, which a test that builds reads.\n	GoCache string\n", "	// GoCache is go's build cache, which a test that builds reads.\n	GoCache string\n	// Every is told each path a rule refused, by which program, and what the run was shown there.\n	Every func(rule Rule, name string, by string, seen string)\n"),
     ("judged.look(look, run.sights[look])", "judged.now = run.sights[look].every()\n		judged.look(look, run.sights[look])"),
     ("&judging{job, run, Questions{}, map[Rule]*Refusal{}, map[string]bool{}}", '&judging{job, run, Questions{}, map[Rule]*Refusal{}, map[string]bool{}, ""}'))
edit('judging.go', ("	unfolded  map[string]bool\n}\n", '''	unfolded  map[string]bool
	now       string
}

// every is what the run was shown and did at one path, in words.
func (seen *sight) every() string {
	said := seen.String()
	for _, each := range []struct {
		is   bool
		name string
	}{{seen.Content, ", read"}, {seen.Listed, ", listed"}, {seen.Made, ", made"}, {seen.Failed != "", ", " + seen.Failed}} {
		if each.is {
			said += each.name
		}
	}
	return said
}

// Heard says the run was shown name, or made it.
func (run *Run) Heard(name string) bool {
	return run.sights[lookAt{name, true}] != nil || run.sights[lookAt{name, false}] != nil || run.isOwn(name)
}
'''), ("func (judged *judging) refuse(rule Rule, name string, by string) {\n", "func (judged *judging) refuse(rule Rule, name string, by string) {\n	if judged.job.Every != nil {\n		judged.job.Every(rule, name, by, judged.now)\n	}\n"))
