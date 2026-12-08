package main

import "time"

type testProfile struct {
	Path   string         `json:"path"`
	Worker int            `json:"worker"`
	Start  float64        `json:"start"`
	End    float64        `json:"end"`
	Phases []phaseProfile `json:"phases"`
	owner  *runProfile
}
type phaseProfile struct {
	Stage string  `json:"stage"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Hit   bool    `json:"hit,omitempty"`
}

func newRunProfile() *runProfile { return &runProfile{origin: time.Now()} }
func (profile *testProfile) finish() {
	if profile == nil {
		return
	}
	profile.End = profile.owner.offset()
	profile.owner.mutex.Lock()
	profile.owner.Tests = append(profile.owner.Tests, profile)
	profile.owner.mutex.Unlock()
}
func (profile *testProfile) command(stage string, execute func() execution) execution {
	if profile == nil {
		return execute()
	}
	start := profile.owner.offset()
	result := execute()
	profile.Phases = append(profile.Phases, phaseProfile{Stage: stage, Start: start, End: profile.owner.offset()})
	return result
}
func (profile *testProfile) observation(
	stage string,
	cache *resultCache,
	key string,
	execute func() (execution, bool),
) execution {
	if profile == nil {
		return cache.observe(key, execute)
	}
	start := profile.owner.offset()
	hit := true
	result := cache.observe(key, func() (execution, bool) { hit = false; return execute() })
	profile.Phases = append(
		profile.Phases,
		phaseProfile{Stage: stage, Start: start, End: profile.owner.offset(), Hit: hit},
	)
	return result
}
