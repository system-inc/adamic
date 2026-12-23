package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// runtimeNotYetStop is a run-time NotYet (#zhgxzjg, Adamic, Nov 2): an honest stop where a key, a
// receiver or how an object holds a field can't be known before the read. It's no type lie, so it never sits
// among the negative witnesses. Both backends stop with exit 70 and the entry's one allowlisted message after
// printing exactly what Node printed so far, and Node, running the source, goes on to the end. A form of
// runtimeNotYetNativeForms is native's alone: the JavaScript backend answers it whole, as Node does.
type runtimeNotYetStop struct {
	Path        string `json:"path"`
	RulingTask  string `json:"ruling_task"`
	LiftingTask string `json:"lifting_task"`
	Stderr      string `json:"stderr"`
}
type runtimeNotYetStopList struct {
	Comment string                       `json:"_comment"`
	Stops   map[string]runtimeNotYetStop `json:"stops"`
}

// runtimeNotYetForms is the closed allowlist of run-time NotYet messages, each followed by
// " (reading 'key')", and the ruling that made each. The words are go/compiler/ir's DynamicKeyedStops, the
// nine a ruled fixture reaches. The table's two compiler-bug stops never qualify, and nor does a form
// not here: a new one needs Adamic's ruling and its line here. A Stats field's stop left with #6xfkdwj:
// both backends answer every field, and only a wasm32-wasi build stops on one, which no fixture of
// this list runs.
var runtimeNotYetForms = map[string]string{
	"a primitive receiver's properties aren't read yet":                     "#zhgxzjg",
	"a method isn't read by a run-time key yet":                             "#zhgxzjg",
	"a name beginning with # isn't read by a run-time key yet":              "#zhgxzjg",
	"__proto__ isn't read by a run-time key yet":                            "#0sps03r",
	"a class instance's constructor isn't read by a run-time key yet":       "#0sps03r",
	"this runtime value's properties aren't read by a run-time key yet":     "#0sps03r",
	"an Error property Node sets and the native Error lacks isn't read yet": "#zhgxzjg",
	"an object literal's getter isn't read by a run-time key yet":           "#zhgxzjg",
	"a function's properties aren't read by a run-time key yet":             "#zhrjf2t",
}

// runtimeNotYetMessage is a stop's whole stderr: one line, its form, and the key it was reading.
var runtimeNotYetMessage = regexp.MustCompile(`^adamic: panic: (.+?) \(reading '([^\n]*)'\)\n$`)

// runtimeNotYetConversions is the second closed allowlist, of the keyless stops String and a template
// make of an unknown (lower/to_primitive.go, #09dvwny, Adamic, Nov 3): each what, said whole as
// "adamic: panic: converting <what> to a string is not yet lowered\n", and the ruling that made it. Only
// these exact words qualify, never a pattern over the shape: a fourth what needs Adamic's ruling and its
// line here.
var runtimeNotYetConversions = map[string]string{
	"an object whose own toString is a function this program can't name": "#09dvwny",
	"an array of only numbers, booleans, null or undefined":              "#09dvwny",
	"a class object": "#09dvwny",
}

// The keyless shape's two ends, around its what.
const (
	runtimeNotYetConversionPrefix = "adamic: panic: converting "
	runtimeNotYetConversionSuffix = " to a string is not yet lowered\n"
)

// runtimeNotYetKeyless is the third closed allowlist, of keyless stops that aren't a conversion: each
// message whole, said as "adamic: panic: <message>\n", and the ruling that made it. Object.keys of a
// runtime host value names no key it was reading and converts nothing, so it has neither the keyed
// shape nor the conversion sentence (#ey7aysy, Adamic, Nov 4, under #0sps03r). A collator's compare
// stops whole too, with neither string it was handed, since operands would put run-time data in an
// entry (#zjndrx5, Adamic, Nov 7 06:39Z), and so does a collator's construction from a defined locale,
// with no locale in it (#zjndrx5, Adamic, Nov 7 06:48Z), both lifted by #s82g5nx. clearTimeout of an
// object that isn't a timer but holds a truthy _onTimeout, which Node would unenroll, reads no key
// either (Adamic, #995spev, Nov 7), and neither does setTimeout's value called with more arguments
// than it forwards, which names none of them (Adamic, #995spev, Nov 13, lifted by #8q1pjsp). Only
// these exact words qualify, matched against the whole stderr: a new message needs Adamic's ruling and
// its line here.
// An Error's newly enumerable name or absent message stops whole too, with no key read or
// conversion (Adamic, Nov 13, #z4a9p9e); #ejcaz75 lifts the stop.
// An Error's unknown own key stops keylessly (Adamic, Nov 23, #hh1cezv,
// applying Adamic.md#runtime-notyet.honest-stop, lifted by #nw1kfem). A key no one sets on the
// Error, where Node answers false, stops too: an over-stop that fails closed,
// counted by #nw1kfem.
// A SpreadWith literal's source stored as anything but a plain object or a class instance, whose own keys Node
// copies, stops whole too, on both backends alike (Adamic, Nov 26, #k7g6f9h, under #7fg2fp3's form; lifted by
// #n0744ek): ir.SpreadWithSourceStop says it.
// The checked dictionary view's cast stops whole, in two forms Adamic ruled on #2v3xtgm (Nov 23 04:14Z and Nov 24
// 09:44Z, under #7fg2fp3's form; lifted by #28ryata): ir.DictionaryViewRecordStop and DictionaryViewReferencesStop.
var runtimeNotYetKeyless = map[string]string{
	"an Error's own property isn't represented yet":       "#hh1cezv",
	ir.JsonErrorWriteStop:                                 "#z4a9p9e",
	"this runtime value's own keys aren't enumerated yet": "#0sps03r",
	"Intl.Collator's compare isn't built yet":             "#zjndrx5",
	"Intl.Collator with a defined locale isn't built yet": "#zjndrx5",
	"clearTimeout of an object that isn't a timer but holds _onTimeout isn't built yet; " +
		"pass clearTimeout only what setTimeout or setInterval returned, or undefined": "#995spev",
	"a host function called with more arguments than it forwards isn't built yet": "#995spev",

	// A SpreadWith literal's source not stored as a plain object (#k7g6f9h).
	ir.SpreadWithSourceStop: "#k7g6f9h",

	// A targetless unknown[] element read cannot decode its slot (#v6st7tf).
	ir.UnknownElementRepresentationStop: "#v6st7tf",

	// The checked dictionary view's two stops (Adamic, Nov 23 and 24, #2v3xtgm, under #7fg2fp3's form; lifted
	// by #28ryata): object cast to MapLike<unknown> stops at the cast when the value isn't a record, and when
	// it's a record whose values aren't held as references, on both backends alike.
	ir.DictionaryViewRecordStop:     "#2v3xtgm",
	ir.DictionaryViewReferencesStop: "#2v3xtgm",

	// An undefined array.sort comparator stops until JavaScript's default sort is built (#t73360z).
	ir.SortWithoutComparatorStop: "#v48gxes",
}

// runtimeNotYetKeylessPrefix is what every keyless message is said after.
const runtimeNotYetKeylessPrefix = "adamic: panic: "

// runtimeNotYetNativeForms is the closed allowlist of the stops native makes alone, each said as
// "adamic: panic: <file>:<line>:<column>: <form> (reading 'key')", or (writing 'key') for a write's, and the ruling
// that made it. The JavaScript backend holds one value one way, so it has nothing to stop at: its run must equal
// Node's whole. A field held as a bare number or boolean, read through a wider type, is one (Adamic, Dec 23,
// #nsg2vpm), and a field held another way, written through a wider type, the other (#20e582f), both lifted by
// #wrgk8wr: the program is valid and Node is right, and how the object holds the field can't be known before then.
var runtimeNotYetNativeForms = map[string]string{
	ir.FieldHeldBareStop:    "#nsg2vpm",
	ir.FieldHeldWrittenStop: "#20e582f",
}

// runtimeNotYetSitedMessage is a sited stop's whole stderr: the one anchored site, then the form and the key it
// was reading or writing. The file is the display name relative to the entry's directory, never a machine's path.
var runtimeNotYetSitedMessage = regexp.MustCompile(
	`^adamic: panic: [^/\n:][^\n:]*\.(?:a|ts):[1-9][0-9]*:[1-9][0-9]*: (.+?) \((reading|writing) '[^\n]*'\)\n$`,
)

// taskReference is a task named as the lists name one, #id.
var taskReference = regexp.MustCompile(`^#[0-9a-z]+$`)

// runtimeNotYetForm is the allowlisted form the stop message says, with the ruling that made it, or
// false: a sited form of runtimeNotYetNativeForms, a keyed form of runtimeNotYetForms, a keyless conversion of
// runtimeNotYetConversions, or a whole keyless message of runtimeNotYetKeyless, the message whole in both
// keyless cases. A compiler bug said out loud never qualifies, even if its words were listed.
func runtimeNotYetForm(stderr string) (string, string, bool) {
	if strings.Contains(stderr, "compiler bug") {
		return "", "", false
	}
	if message := runtimeNotYetSitedMessage.FindStringSubmatch(stderr); message != nil {
		// Only the write's form says it was writing.
		ruling, allowed := runtimeNotYetNativeForms[message[1]]
		if allowed && (message[2] == "writing") == (message[1] == ir.FieldHeldWrittenStop) {
			return message[1], ruling, true
		}
	}
	if message := runtimeNotYetMessage.FindStringSubmatch(stderr); message != nil {
		ruling, allowed := runtimeNotYetForms[message[1]]
		return message[1], ruling, allowed
	}
	for what, ruling := range runtimeNotYetConversions {
		if stderr == runtimeNotYetConversionPrefix+what+runtimeNotYetConversionSuffix {
			return what, ruling, true
		}
	}
	for message, ruling := range runtimeNotYetKeyless {
		if stderr == runtimeNotYetKeylessPrefix+message+"\n" {
			return message, ruling, true
		}
	}
	return "", "", false
}
func readRuntimeNotYetStops(path string) (runtimeNotYetStopList, error) {
	var list runtimeNotYetStopList
	data, readError := os.ReadFile(path)
	if readError != nil {
		return list, readError
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&list); decodeError != nil {
		return list, decodeError
	}
	var extra json.RawMessage
	if decodeError := decoder.Decode(&extra); decodeError != io.EOF {
		return list, fmt.Errorf("run-time NotYet list has trailing JSON")
	}
	if !strings.Contains(list.Comment, "Adding an entry is a ruling") ||
		!strings.Contains(list.Comment, "@system_adamic") ||
		list.Stops == nil {
		return list, fmt.Errorf("run-time NotYet list needs its ruling header and stops object")
	}
	for hash, stop := range list.Stops {
		if !validContentHash(hash) {
			return list, fmt.Errorf("invalid run-time NotYet content hash %q", hash)
		}
		if !repositoryPath(stop.Path) {
			return list, fmt.Errorf("run-time NotYet needs its program's repository path: %s", hash)
		}
		if !taskReference.MatchString(stop.RulingTask) ||
			!taskReference.MatchString(stop.LiftingTask) ||
			stop.LiftingTask == stop.RulingTask {
			return list, fmt.Errorf("run-time NotYet needs its ruling task and the task that lifts it: %s", hash)
		}
		_, ruling, allowed := runtimeNotYetForm(stop.Stderr)
		if !allowed {
			return list, fmt.Errorf("run-time NotYet stop message is not a ruled form: %s", hash)
		}
		if stop.RulingTask != ruling {
			return list, fmt.Errorf(
				"run-time NotYet ruling task %s is not its form's ruling %s: %s",
				stop.RulingTask,
				ruling,
				hash,
			)
		}
	}
	return list, nil
}

// acceptsRuntimeNotYet says a run is the listed stop: Node runs the source to the end, exit 0, printing
// more than the backends did, and each backend prints exactly Node's first bytes, then stops with exit 70
// and the entry's whole message. Under a native-only form native does that, and JavaScript equals Node.
func acceptsRuntimeNotYet(stop runtimeNotYetStop, node, javascript, native observation) bool {
	if node.Error != "" || node.Exit != 0 {
		return false
	}
	stopping := []observation{javascript, native}
	if form, _, allowed := runtimeNotYetForm(stop.Stderr); allowed && runtimeNotYetNativeForms[form] != "" {
		if javascript.Error != "" || javascript.Exit != node.Exit || javascript.Stdout != node.Stdout {
			return false
		}
		stopping = []observation{native}
	}
	for _, backend := range stopping {
		if backend.Error != "" || backend.Exit != 70 || backend.Stderr != stop.Stderr {
			return false
		}
	}
	return (len(stopping) == 1 || javascript.Stdout == native.Stdout) &&
		strings.HasPrefix(node.Stdout, native.Stdout) &&
		len(node.Stdout) > len(native.Stdout)
}

// runtimeNotYetRelated schedules a listed program, or an edit at a listed path, for a run, as
// negativeRelated does. The exemption still comes only from contentHash.
func runtimeNotYetRelated(path string, source []byte, list runtimeNotYetStopList) bool {
	if _, listed := list.Stops[contentHash(source)]; listed {
		return true
	}
	for _, stop := range list.Stops {
		if path == stop.Path {
			return true
		}
	}
	return false
}
