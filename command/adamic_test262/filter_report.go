package main

import "sort"

// filterReport is one directory filter's counts. Directories are the folders that hold tests.
type filterReport struct {
	Path           string        `json:"path"`
	Pass           int           `json:"pass"`
	Fail           int           `json:"fail"`
	Refused        int           `json:"refused"`
	Crashed        int           `json:"crashed"`
	Skipped        int           `json:"skipped"`
	Unrun          int           `json:"unrun,omitempty"`
	Total          int           `json:"total"`
	Directories    []dirCount    `json:"directories"`
	RefusalReasons []reasonCount `json:"refusalReasons"`
	SkipReasons    []reasonCount `json:"skipReasons"`
	CrashReasons   []reasonCount `json:"crashReasons"`
	FailReasons    []reasonCount `json:"failReasons"`
	Passes         []string      `json:"passes,omitempty"`
	Adaptations    []reasonCount `json:"adaptations,omitempty"`
	directories    map[string]*dirCount
	refusalReasons map[string]int
	skipReasons    map[string]int
	crashReasons   map[string]int
	failReasons    map[string]int
	adaptations    map[string]int
}

func (report *filterReport) add(one result) {
	if report.directories == nil {
		report.directories = map[string]*dirCount{}
		report.refusalReasons = map[string]int{}
		report.skipReasons = map[string]int{}
		report.crashReasons = map[string]int{}
		report.failReasons = map[string]int{}
		report.adaptations = map[string]int{}
	}
	directory := report.directories[one.Directory]
	if directory == nil {
		directory = &dirCount{Path: one.Directory}
		report.directories[one.Directory] = directory
	}
	directory.Total++
	report.Total++
	switch one.Kind {
	case outcomePass:
		report.Pass++
		directory.Pass++
		report.Passes = append(report.Passes, one.Path)
	case outcomeFail:
		report.Fail++
		directory.Fail++
		report.failReasons[one.Reason]++
	case outcomeRefused:
		report.Refused++
		directory.Refused++
		report.refusalReasons[reasonOr(one.Reason)]++
	case outcomeCrashed:
		report.Crashed++
		directory.Crashed++
		report.crashReasons[reasonOr(one.Reason)]++
	case outcomeSkipped:
		report.Skipped++
		directory.Skipped++
		report.skipReasons[reasonOr(one.Reason)]++
	case outcomeUnrun:
		report.Unrun++
		directory.Unrun++
	}
	for kind, count := range one.Adaptations {
		report.adaptations[kind] += count
	}
}

func (report *filterReport) finish() {
	for _, directory := range report.directories {
		report.Directories = append(report.Directories, *directory)
	}
	sort.Slice(
		report.Directories,
		func(left int, right int) bool { return report.Directories[left].Path < report.Directories[right].Path },
	)
	report.RefusalReasons = sortedReasons(report.refusalReasons)
	report.SkipReasons = sortedReasons(report.skipReasons)
	report.CrashReasons = sortedReasons(report.crashReasons)
	report.FailReasons = sortedReasons(report.failReasons)
	report.Adaptations = sortedReasons(report.adaptations)
	sort.Strings(report.Passes)
}
