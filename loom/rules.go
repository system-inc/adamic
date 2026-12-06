// Package loom holds the rules Loom's queue runs main's line by. A rule changes only by landing a change to rules.json
// here: the queue's rule.changed event names the landed commit that changed it and carries the file's value exactly,
// so the log never says a rule moved without the code that moved it (Loom's contract v1, section 4).
package loom

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
)

//go:embed rules.json
var rulesJson []byte

// Rules is rules.json: every rule the file sets, each in the shape the queue's `POST /rules` takes for it.
type Rules struct {
	// Blocks: with them on, the queue opens a block of every checked change waiting, in line order up to the budget,
	// the instant no block is in flight, and the longest green prefix lands.
	Blocks *BlocksRule `json:"blocks"`
	// Restack: with it on, a change whose base main moved past is merged onto main's tip and tested there, not parked.
	Restack *RestackRule `json:"restack"`
	// First: changes the queue puts at the head of the next block to open, ahead of the line, as it does a change to
	// these rules. Optional; each a change id, once (Loom 0.8.15).
	First []string `json:"first"`
	// Admission: the admission bounds, each bound off while absent (Loom 0.8.93, #qvcm8ez), read under admission or
	// door. Optional, never null, and refused when the file names both keys.
	Admission *AdmissionRule `json:"admission"`
	// Witness: the witness of main (Loom 0.8.589, #6ayc2q8), a box off the line building main's tip cold and running
	// every unit. Optional, and never null; absent turns it off.
	Witness *WitnessRule `json:"witness"`
}

// WitnessRule is the witness of main: a witness of main's tip every Every landings, or Hours after the last one while a
// landing a narrow key decided waits for one, on the first of Machines with none running. Every is from 1 to
// MaximumWitnessEvery, Hours from 1 to MaximumWitnessHours, and Machines 1 to MaximumWitnessMachines box names, each
// once, all three required but Machines, which a rule naming FullBlock and no At may leave out (Loom's #y9xkr81): the
// full block's rule alone, no witness of main run, its dues proved by the full block. At, optional (Loom 0.8.909,
// #h9p10te), is a UTC time of day "HH:MM" when the queue makes a due each day. FullBlock, optional (Loom 0.8.1132,
// #xtymtgv), names the box whose fresh take of a block runs it as a full witness, at most once each Hours. The lander's
// WitnessRule, and the queue's (QueueRules.ts).
type WitnessRule struct {
	Every     int                   `json:"every"`
	Hours     int                   `json:"hours"`
	Machines  []string              `json:"machines"`
	At        *string               `json:"at"`
	FullBlock *WitnessFullBlockRule `json:"fullBlock"`
}

// WitnessFullBlockRule is the full-witness block (#xtymtgv): Box, a box name, and Hours, from 1 to MaximumWitnessHours,
// both required, as the queue's checkWitnessFullBlock reads it.
type WitnessFullBlockRule struct {
	Box   string `json:"box"`
	Hours int    `json:"hours"`
}

// MaximumWitnessEvery, MaximumWitnessHours and MaximumWitnessMachines are the queue's: a thousand landings, a week, and
// as many boxes as it leases blocks to (Loom's lander/rules.go).
const (
	MaximumWitnessEvery    = 1000
	MaximumWitnessHours    = 168
	MaximumWitnessMachines = 8
)

// AdmissionRule is the admission bounds, each a whole number from 1 to MaximumAdmissionBound while present:
// pacedAfter (an owner whose changes go red waits), waiting (the most an owner has on its way), files and lines (the
// largest diff), and heavy (the most units a block prefix's plan moves before its change rides apart from light ones;
// a declared rekey is heavy at any count, #mdect20), and censusWithin (the census door, #1kz9c3d: a checked change
// joins no block until the planner has censused its own diff, and this many minutes on the queue's clock with no
// census let it in). The bounds the lander reads.
type AdmissionRule struct {
	PacedAfter   *int64 `json:"pacedAfter"`
	Waiting      *int64 `json:"waiting"`
	Files        *int64 `json:"files"`
	Lines        *int64 `json:"lines"`
	Heavy        *int64 `json:"heavy"`
	CensusWithin *int64 `json:"censusWithin"`
}

// MaximumAdmissionBound is the queue's largest safe integer, 2^53-1 (Loom's lander/rules.go).
const MaximumAdmissionBound = 1<<53 - 1

type BlocksRule struct {
	On     *bool `json:"on"`
	Budget *int  `json:"budget"`
	// Sizing: each block's size from the red rate on the queue's log, the budget standing only without it. Optional
	// (Loom 0.8.19, #hr7v2wc).
	Sizing *SizingRule `json:"sizing"`
	// Depth: the most blocks in flight, each pipelined on the last prefix of the one below it, from DefaultBlocksDepth
	// to MaximumBlocksDepth. Optional, and never null; absent reads as 2 (Loom 0.8.71, #wpcbqpd).
	Depth *int `json:"depth"`
	// HeavyMaximum: the most changes a block of heavy changes holds, below what sizing gives, from 1 to
	// MaximumBlocksHeavyMaximum. Optional, and never null; absent reads as sizing alone (#heavymax).
	HeavyMaximum *int `json:"heavyMaximum"`
	// Builders: the boxes the queue leases whole blocks to, 1 to MaximumBlocksBuilders host names, each once. Optional,
	// and never null or empty, as the queue refuses both; absent reads as no box leased (Loom 0.8.375, the one-box
	// loop, #mxbymz5; empty refused on #hp18dwz).
	Builders []string `json:"builders"`
	// TipFirst: a leased block plans its tip first, a green tip landing the whole block and a red one bisecting.
	// Optional, and never null; absent reads as off (Loom 0.8.375, #fz4vetb).
	TipFirst *bool `json:"tipFirst"`
	// Stacked: a stacked child waits for a block behind its parent, which the queue honors only while replay is on too.
	// Optional, and never null; absent reads as off (Loom 0.8.678, #tyncw8b).
	Stacked *bool `json:"stacked"`
	// Lanes: a block opens beside the tower, on main, when nothing in flight is its stack parent, and lands over the
	// other lanes' landings only where every prefix cleared over them. Optional, and never null; absent reads as off
	// (#sera6j6, #6jrhgp7).
	Lanes *bool `json:"lanes"`
	// RentedImages: the images a rented machine's row may name for the queue to grant it blocks, 1 to
	// MaximumBlocksRentedImages digests of 64 lowercase hex, each once. Optional, and never null or empty (#gpvqwbx).
	RentedImages []string `json:"rentedImages"`
	// RentedGrants: the queue's grants to rented machines, on or off. Optional, and never null (#gpvqwbx).
	RentedGrants *bool `json:"rentedGrants"`
	// BuildAhead: the boxes that build ahead, 1 to MaximumBlocksBuilders box names, each once, as builders. Optional,
	// and never null or empty (#ky92dq4).
	BuildAhead []string `json:"buildAhead"`
	// Measure: a block's measure, its numbers written into its landing by the line. Optional, and never null; absent
	// reads as off (#bkg8c0h).
	Measure *bool `json:"measure"`
	// LiveHoleHands: the hands whose first list may be marked live-hole, taking the lowest unleased block's place, 1 to
	// MaximumBlocksLiveHoleHands hand names, each once. Optional, and never null or empty; absent reads as no hand
	// (#rgwwnrr, #hp18dwz).
	LiveHoleHands []string `json:"liveHoleHands"`
	// Probes: the most bisect probes a red tip-first block holds at once, each a free builder's run of a prefix inside
	// the bisect, a whole number from 0 to MaximumBlocksProbes. Optional, and never null; absent or 0 reads as off
	// (#z0pt7fv).
	Probes *int `json:"probes"`
}

// DefaultBlocksDepth and MaximumBlocksDepth are the queue's: one standing block and one on it, and the deepest tower;
// MaximumBlocksBuilders the most boxes it leases blocks to (Loom's lander/rules.go).
const (
	DefaultBlocksDepth    = 2
	MaximumBlocksDepth    = 32
	MaximumBlocksBuilders = 8
	// MaximumBlocksHeavyMaximum, MaximumBlocksRentedImages and MaximumBlocksLiveHoleHands are the queue's
	// MaximumBlocksHeavyMaximum, MaximumRentedImages and maximumLiveHoleHands (QueueRules.ts), and the lander's.
	MaximumBlocksHeavyMaximum  = 16
	MaximumBlocksRentedImages  = 16
	MaximumBlocksLiveHoleHands = 8
	// MaximumBlocksProbes is the queue's maximumBlockProbes (QueueRules.ts, #z0pt7fv).
	MaximumBlocksProbes = 8
)

// SizingRule is a block-size policy: the largest block whose chance of coming back all green, at the red rate of the
// last Window decided branches, is at least Target, clamped to Minimum and Maximum.
type SizingRule struct {
	Minimum *int     `json:"minimum"`
	Maximum *int     `json:"maximum"`
	Target  *float64 `json:"target"`
	Window  *int     `json:"window"`
}

// MaximumSizingWindow is the queue's: the most decided branches a window reads (Loom's lander/rules.go).
const MaximumSizingWindow = 200

type RestackRule struct {
	On *bool `json:"on"`
}

// witnessAtPattern is the queue's WitnessAtPattern and the lander's: a UTC time of day, hours 00 to 23 and minutes 00
// to 59, two digits each.
var witnessAtPattern = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

// changeIdPattern is a change id as the queue mints it, the lander's own test (Loom's lander/rules.go).
var changeIdPattern = regexp.MustCompile(`^chg_[0-9a-hjkmnp-tv-z]{26}$`)

// builderPattern is a box name as a coordinator token's box claim carries it, the Loom Worker's Token.ts BoxPattern and
// the lander's own (Node on #kqsehcq), so a rules name no token can carry is refused rather than never leased.
var builderPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,31}$`)

// handPattern is a hand's name, the Loom Worker's Token.ts HandPattern and the lander's.
var handPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// imageDigestPattern is an image digest as the queue reads one, 64 lowercase hex (Blobs.ts Sha256Pattern), and the
// lander's.
var imageDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ReadRules is rules.json as landed with this package.
func ReadRules() (Rules, error) {
	return ParseRules(rulesJson)
}

// ParseRules reads a rules file strictly: a rule the queue doesn't know, a field a rule doesn't take, a missing field,
// a budget that isn't a whole number of 1 or more, any blocks key, admission bounds or a witness the lander would
// refuse, admission bounds named under both admission and door, or anything after the object is refused, so a typo
// can't land as a rule nobody meant. Every blocks key the queue's checkLandedRules takes is read here, with the
// lander's bounds and words (#hp18dwz): the queue takes a key first, the lander second, and this package third, and
// only then may rules.json name it.
func ParseRules(data []byte) (Rules, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var file struct {
		Rules
		// Door: the admission bounds under their other key, which a file may name in admission's place.
		Door *AdmissionRule `json:"door"`
	}
	if decodeError := decoder.Decode(&file); decodeError != nil {
		return Rules{}, fmt.Errorf("rules.json: %w", decodeError)
	}
	rules := file.Rules
	if decodeError := decoder.Decode(&struct{}{}); !errors.Is(decodeError, io.EOF) {
		return Rules{}, errors.New("rules.json: something after the rules object")
	}
	if rules.Blocks == nil || rules.Blocks.On == nil || rules.Blocks.Budget == nil {
		return Rules{}, errors.New("rules.json: blocks needs on and budget")
	}
	if *rules.Blocks.Budget < 1 {
		return Rules{}, fmt.Errorf(
			"rules.json: blocks' budget is %d, and a block holds at least one change",
			*rules.Blocks.Budget,
		)
	}
	if sizing := rules.Blocks.Sizing; sizing != nil {
		if sizing.Minimum == nil || sizing.Maximum == nil || sizing.Target == nil || sizing.Window == nil {
			return Rules{}, errors.New("rules.json: blocks' sizing needs minimum, maximum, target and window")
		}
		if *sizing.Minimum < 1 ||
			*sizing.Maximum < *sizing.Minimum ||
			!(*sizing.Target > 0 && *sizing.Target < 1) ||
			*sizing.Window < 1 ||
			*sizing.Window > MaximumSizingWindow {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' sizing needs 1 <= minimum <= maximum, target above 0 and below 1, and window from 1 to %d",
				MaximumSizingWindow,
			)
		}
	}
	// Present or absent, never null, as the lander reads it: a null decodes as absent, so it's read from the raw
	// object.
	var raw struct {
		Blocks    map[string]json.RawMessage `json:"blocks"`
		Admission json.RawMessage            `json:"admission"`
		Door      json.RawMessage            `json:"door"`
		Witness   json.RawMessage            `json:"witness"`
	}
	if decodeError := json.Unmarshal(data, &raw); decodeError != nil {
		return Rules{}, fmt.Errorf("rules.json: %w", decodeError)
	}
	if depth, present := raw.Blocks["depth"]; present {
		if bytes.Equal(bytes.TrimSpace(depth), []byte("null")) || rules.Blocks.Depth == nil {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' depth is %s, and it's a whole number from %d to %d",
				depth,
				DefaultBlocksDepth,
				MaximumBlocksDepth,
			)
		}
		if *rules.Blocks.Depth < DefaultBlocksDepth || *rules.Blocks.Depth > MaximumBlocksDepth {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' depth is %d, and it's from %d to %d",
				*rules.Blocks.Depth,
				DefaultBlocksDepth,
				MaximumBlocksDepth,
			)
		}
	}
	if builders, present := raw.Blocks["builders"]; present {
		if bytes.Equal(bytes.TrimSpace(builders), []byte("null")) {
			return Rules{}, errors.New("rules.json: blocks' builders is null, and it's a list of host names")
		}
		if len(rules.Blocks.Builders) == 0 || len(rules.Blocks.Builders) > MaximumBlocksBuilders {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' builders names %d boxes, and it names 1 to %d host names",
				len(rules.Blocks.Builders),
				MaximumBlocksBuilders,
			)
		}
		seen := map[string]bool{}
		for _, box := range rules.Blocks.Builders {
			if !builderPattern.MatchString(box) || seen[box] {
				return Rules{}, fmt.Errorf("rules.json: blocks' builders names host names, each once, not %q", box)
			}
			seen[box] = true
		}
	}
	if tipFirst, present := raw.Blocks["tipFirst"]; present &&
		(bytes.Equal(bytes.TrimSpace(tipFirst), []byte("null")) || rules.Blocks.TipFirst == nil) {
		return Rules{}, fmt.Errorf("rules.json: blocks' tipFirst is %s, and it's true or false", tipFirst)
	}
	if stacked, present := raw.Blocks["stacked"]; present &&
		(bytes.Equal(bytes.TrimSpace(stacked), []byte("null")) || rules.Blocks.Stacked == nil) {
		return Rules{}, fmt.Errorf("rules.json: blocks' stacked is %s, and it's true or false", stacked)
	}
	for name, flag := range map[string]*bool{
		"lanes":        rules.Blocks.Lanes,
		"rentedGrants": rules.Blocks.RentedGrants,
		"measure":      rules.Blocks.Measure,
	} {
		if value, present := raw.Blocks[name]; present &&
			(bytes.Equal(bytes.TrimSpace(value), []byte("null")) || flag == nil) {
			return Rules{}, fmt.Errorf("rules.json: blocks' %s is %s, and it's true or false", name, value)
		}
	}
	if heavyMaximum, present := raw.Blocks["heavyMaximum"]; present {
		if bytes.Equal(bytes.TrimSpace(heavyMaximum), []byte("null")) ||
			rules.Blocks.HeavyMaximum == nil ||
			*rules.Blocks.HeavyMaximum < 1 ||
			*rules.Blocks.HeavyMaximum > MaximumBlocksHeavyMaximum {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' heavyMaximum is %s, and it's a whole number from 1 to %d",
				heavyMaximum,
				MaximumBlocksHeavyMaximum,
			)
		}
	}
	if probes, present := raw.Blocks["probes"]; present {
		if bytes.Equal(bytes.TrimSpace(probes), []byte("null")) ||
			rules.Blocks.Probes == nil ||
			*rules.Blocks.Probes < 0 ||
			*rules.Blocks.Probes > MaximumBlocksProbes {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' probes is %s, and it's a whole number from 0 to %d",
				probes,
				MaximumBlocksProbes,
			)
		}
	}
	// The lists the queue took since stacked, as the lander reads them: 1 to their most names, each matching its
	// pattern, each once, never null or empty.
	for _, list := range []struct {
		name, what string
		names      []string
		most       int
		pattern    *regexp.Regexp
	}{
		{
			"rentedImages",
			"image digests of 64 lowercase hex",
			rules.Blocks.RentedImages,
			MaximumBlocksRentedImages,
			imageDigestPattern,
		},
		{"buildAhead", "box names", rules.Blocks.BuildAhead, MaximumBlocksBuilders, builderPattern},
		{"liveHoleHands", "hand names", rules.Blocks.LiveHoleHands, MaximumBlocksLiveHoleHands, handPattern},
	} {
		value, present := raw.Blocks[list.name]
		if !present {
			continue
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || len(list.names) == 0 || len(list.names) > list.most {
			return Rules{}, fmt.Errorf(
				"rules.json: blocks' %s is %s, and it's 1 to %d %s, each once",
				list.name,
				value,
				list.most,
				list.what,
			)
		}
		seen := map[string]bool{}
		for _, name := range list.names {
			if !list.pattern.MatchString(name) || seen[name] {
				return Rules{}, fmt.Errorf(
					"rules.json: blocks' %s names %s, each once, not %q",
					list.name,
					list.what,
					name,
				)
			}
			seen[name] = true
		}
	}
	// The admission bounds read under admission or door, and a file naming both is refused whatever either holds, null
	// included, so no bound is read from one key while the other says something else. Each refusal names the key the
	// file used.
	key, admission := "admission", raw.Admission
	if raw.Door != nil {
		if raw.Admission != nil {
			return Rules{}, errors.New(
				"rules.json: names the admission bounds under both admission and door, and they're read under one key",
			)
		}
		key, admission = "door", raw.Door
		rules.Admission = file.Door
	}
	if admission != nil {
		var bounds map[string]json.RawMessage
		if bytes.Equal(bytes.TrimSpace(admission), []byte("null")) || json.Unmarshal(admission, &bounds) != nil {
			return Rules{}, fmt.Errorf("rules.json: %s is %s, and it's an object of bounds", key, admission)
		}
		for name, bound := range map[string]*int64{
			"pacedAfter":   rules.Admission.PacedAfter,
			"waiting":      rules.Admission.Waiting,
			"files":        rules.Admission.Files,
			"lines":        rules.Admission.Lines,
			"heavy":        rules.Admission.Heavy,
			"censusWithin": rules.Admission.CensusWithin,
		} {
			if _, present := bounds[name]; present && (bound == nil || *bound < 1 || *bound > MaximumAdmissionBound) {
				return Rules{}, fmt.Errorf(
					"rules.json: %s's %s is %s, and it's a whole number from 1 to %d",
					key,
					name,
					bounds[name],
					int64(MaximumAdmissionBound),
				)
			}
		}
	}
	if raw.Witness != nil {
		if checkWitnessError := checkWitness(raw.Witness); checkWitnessError != nil {
			return Rules{}, checkWitnessError
		}
	}
	if rules.Restack == nil || rules.Restack.On == nil {
		return Rules{}, errors.New("rules.json: restack needs on")
	}
	seen := map[string]bool{}
	for _, change := range rules.First {
		if !changeIdPattern.MatchString(change) || seen[change] {
			return Rules{}, fmt.Errorf(
				"rules.json: first names change ids (chg_ and 26 base32 characters), each once, not %q",
				change,
			)
		}
		seen[change] = true
	}
	return rules, nil
}

// checkWitness reads the witness as strictly as the lander's parseWitness and the queue's checkWitness: an object of
// every, hours and machines, never null, each present and in its range, and the machines box names, each once, machines
// absent only beside fullBlock and with no at (#y9xkr81, the full block's rule alone); at, when present,
// a UTC time of day "HH:MM"; and fullBlock, when present, exactly {box, hours}, box a box name and hours from 1 to
// MaximumWitnessHours. Any other key is refused by ParseRules' strict decode.
func checkWitness(raw json.RawMessage) error {
	var named map[string]json.RawMessage
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &named) != nil {
		return fmt.Errorf("rules.json: witness is %s, and it's an object {every, hours, machines}", raw)
	}
	for name, most := range map[string]int{"every": MaximumWitnessEvery, "hours": MaximumWitnessHours} {
		value, present := named[name]
		var number int
		if !present ||
			bytes.Equal(bytes.TrimSpace(value), []byte("null")) ||
			json.Unmarshal(value, &number) != nil ||
			number < 1 ||
			number > most {
			return fmt.Errorf("rules.json: witness's %s is %s, and it's a whole number from 1 to %d", name, value, most)
		}
	}
	listed, present := named["machines"]
	_, full := named["fullBlock"]
	_, timed := named["at"]
	// The full block's rule alone (#y9xkr81): no machines and no at, so no witness of main runs. Any other rule names
	// them.
	if present || !full || timed {
		var machines []string
		if !present ||
			bytes.Equal(bytes.TrimSpace(listed), []byte("null")) ||
			json.Unmarshal(listed, &machines) != nil ||
			len(machines) == 0 ||
			len(machines) > MaximumWitnessMachines {
			return fmt.Errorf(
				"rules.json: witness's machines is %s, and it's a list of 1 to %d box names, absent only beside fullBlock with no at",
				listed,
				MaximumWitnessMachines,
			)
		}
		seen := map[string]bool{}
		for _, box := range machines {
			if !builderPattern.MatchString(box) || seen[box] {
				return fmt.Errorf("rules.json: witness's machines names box names, each once, not %q", box)
			}
			seen[box] = true
		}
	}
	if at, present := named["at"]; present {
		var time string
		if json.Unmarshal(at, &time) != nil || !witnessAtPattern.MatchString(time) {
			return fmt.Errorf(`rules.json: witness's at is %s, and it's a UTC time of day "HH:MM"`, at)
		}
	}
	if full, present := named["fullBlock"]; present {
		var fields map[string]json.RawMessage
		if bytes.Equal(bytes.TrimSpace(full), []byte("null")) ||
			json.Unmarshal(full, &fields) != nil ||
			len(fields) != 2 {
			return fmt.Errorf("rules.json: witness's fullBlock is %s, and it's exactly {box, hours}", full)
		}
		var box string
		if json.Unmarshal(fields["box"], &box) != nil || !builderPattern.MatchString(box) {
			return fmt.Errorf("rules.json: witness's fullBlock's box is %s, and it's a box name", fields["box"])
		}
		var hours int
		if json.Unmarshal(fields["hours"], &hours) != nil || hours < 1 || hours > MaximumWitnessHours {
			return fmt.Errorf(
				"rules.json: witness's fullBlock's hours is %s, and it's a whole number from 1 to %d",
				fields["hours"],
				MaximumWitnessHours,
			)
		}
	}
	return nil
}
