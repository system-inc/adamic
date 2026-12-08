package plan

// launchAllowed is what an allow-launch line of executors.txt is about: a declared launcher, by its directory, and a
// house package that launches, by its directory, which the line lets the launcher name one function of.
type launchAllowed struct {
	launcher string
	imported string
}
