package plan

import (
	"math"
	"time"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// fastCheckLeftOut is the check the census door runs itself, so FastCheck leaves it out: Loom runs gofmt at the door
// with the gofmt of the Go release the checkout runs, as the gofmt unit is keyed and built, before it asks for the
// fast check at all.
const fastCheckLeftOut = "gofmt"

// FastCheck is Plan's checks over change at the census door, as run.py's `--list-units --fast-check` ran its listing's
// refusals and its fast check: every check but fastCheckLeftOut, in Plan's order, each to its end whatever the others
// found, timed, with the candidate's checkout at root. It reads what Run reads and judges as Run judges, so the door
// refuses what the block's Plan step would. A change whose paths git can't read is an error, since nothing was judged.
func FastCheck(root string, change gate.Change) (FastChecked, error) {
	read, readError := readJudged(root, change)
	if readError != nil {
		return FastChecked{}, readError
	}
	checked := FastChecked{Seconds: map[string]float64{}}
	for _, each := range checks {
		if each.name == fastCheckLeftOut {
			continue
		}
		started := time.Now()
		found, checkError := each.run(read)
		checked.Seconds[each.name] = math.Round(time.Since(started).Seconds()*1000) / 1000
		if checkError != nil {
			checked.Unrun = append(checked.Unrun, couldntRun(each.name, checkError))
			continue
		}
		for _, finding := range found.reds {
			checked.Reds = append(checked.Reds, each.name+": "+findingLine(finding))
		}
	}
	return checked, nil
}
