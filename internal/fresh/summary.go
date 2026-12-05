package fresh

import (
	"fmt"
	"sort"
	"strings"
)

// summary is what a call does, from its caller's side: what it returns, and the fresh objects that
// reaches, by origin (-1 is outside); what it stored into what its parameters reach (edges); which of
// those it let escape (leaks); whether it ran anything it can't see into (clobbers); and the writes
// it couldn't prove, left to its callers.
type summary struct {
	result   summaryValue
	fields   map[int]map[string]summaryValue
	edges    map[term]map[string]summaryValue
	leaks    []term
	clobbers bool
	deferred map[writeKey]summaryDeferral
}

func (summary *summary) origins() []int {
	seen := map[int]bool{}
	note := func(held summaryValue) {
		for _, origin := range append(append([]int{}, held.strong...), held.weak...) {
			if origin >= 0 {
				seen[origin] = true
			}
		}
	}
	note(summary.result)
	for origin, fields := range summary.fields {
		seen[origin] = true
		for _, held := range fields {
			note(held)
		}
	}
	for _, fields := range summary.edges {
		for _, held := range fields {
			note(held)
		}
	}
	for _, deferred := range summary.deferred {
		note(deferred.holder)
		note(deferred.stored)
	}
	list := []int{}
	for origin := range seen {
		list = append(list, origin)
	}
	sort.Ints(list)
	return list
}

func (summary *summary) edgeTerms() []term {
	list := []term{}
	for key := range summary.edges {
		list = append(list, key)
	}
	sortTerms(list)
	return list
}

func (summary *summary) deferredKeys() []writeKey {
	list := []writeKey{}
	for key := range summary.deferred {
		list = append(list, key)
	}
	sortWriteKeys(list)
	return list
}

func (summary *summary) String() string {
	if summary == nil {
		return "nothing"
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%v clobbers=%v leaks=%v", summary.result, summary.clobbers, summary.leaks)
	fieldsOf := func(prefix string, fields map[string]summaryValue) {
		names := []string{}
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&text, " %s.%q=%v", prefix, name, fields[name])
		}
	}
	for _, origin := range summary.origins() {
		fieldsOf(fmt.Sprint(origin), summary.fields[origin])
	}
	for _, term := range summary.edgeTerms() {
		fieldsOf(fmt.Sprintf("%v", term), summary.edges[term])
	}
	for _, key := range summary.deferredKeys() {
		fmt.Fprintf(&text, " deferred %v=%v,%v", key, summary.deferred[key].holder, summary.deferred[key].stored)
	}
	return text.String()
}

func (summary *summary) equal(other *summary) bool {
	if (summary == nil) != (other == nil) {
		return false
	}
	return summary.String() == other.String()
}
