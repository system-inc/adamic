package lower

import (
	"fmt"
	"strings"

	"github.com/system-inc/adamic/internal/ir"
)

// Scaffold, never for main: what road 3 leaves of the graphql port's stops. skipArrays lets every checkViewArrays
// stop through after noting it, and judged notes, for each read judgeCheckedViewReads demands, its receiver's reach
// and which view origins make it held.
type ga8Road3Record struct {
	skipArrays bool
	lines      []string
}

var ga8Road3 *ga8Road3Record

func (r *ga8Road3Record) add(line string) {
	if len(r.lines) < 400 {
		r.lines = append(r.lines, line)
	}
}

func (l *lowering) ga8Road3Judged(program *ir.Program, graph *allocationFlowGraph, unknown bool, receiver ir.Expression, where, field, family string) {
	reaches := graph.ReachingAllocations(receiver)
	line := fmt.Sprintf("JUDGED %s field %s family %q: program-wide unknown %t, receiver %T reach unknown %t reasons %v sites %d", where, field, family, unknown, receiver, reaches.Unknown, reaches.Reasons, len(reaches.Sites))
	sites := map[int]bool{}
	for _, site := range reaches.Sites {
		sites[site] = true
	}
	resolved := l.narrowingOrigins.resolved()
	names := map[int]string{}
	for key, slot := range l.narrowingOrigins.slots {
		names[slot] = "narrowing " + l.checker.TypeToString(key.source) + " to " + l.checker.TypeToString(key.target)
	}
	var causes []string
	judge := func(label string, origin ir.Expression) {
		viewed, opaque := graph.viewedFrom([]ir.Expression{origin}, true)
		hit := false
		for site := range sites {
			hit = hit || viewed[site]
		}
		if opaque || hit {
			causes = append(causes, fmt.Sprintf("%s (%T): unknown %t, reaches receiver %t", label, origin, opaque, hit))
		}
	}
	for slot, origin := range program.ViewOrigins {
		label := fmt.Sprintf("slot %d", slot)
		if name, named := names[slot]; named {
			label += " " + name
		}
		if origin == nil && resolved[slot] {
			continue
		}
		judge(label, origin)
	}
	for _, narrowing := range program.ViewNarrowings {
		if !resolved[narrowing.Origin] {
			continue
		}
		judge(fmt.Sprintf("value of slot %d %s", narrowing.Origin, names[narrowing.Origin]), narrowing.Value)
	}
	unresolved := 0
	for _, slot := range l.narrowingOrigins.slots {
		if !resolved[slot] {
			unresolved++
		}
	}
	r := ga8Road3
	r.add(line + fmt.Sprintf("; narrowing slots %d unresolved %d; %d causes", len(l.narrowingOrigins.slots), unresolved, len(causes)))
	for index, cause := range causes {
		if index == 40 {
			r.add("  ...")
			break
		}
		r.add("  " + cause)
	}
}

func (r *ga8Road3Record) text() string { return strings.Join(r.lines, "\n") }
