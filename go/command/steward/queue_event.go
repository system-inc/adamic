package main

import "encoding/json"

// queueEvent is one event of a change's log, as `GET /changes/<id>/events` answers each on a line of its own (ahra's
// LoomWireQueueEventSchema): its sequence, time and type, what it is about, by name (a change, its candidate as
// `future`, a run, each text or a number), and its data, kept unread until a reader names the part it reads.
type queueEvent struct {
	Sequence int64                      `json:"seq"`
	At       string                     `json:"at"`
	Type     string                     `json:"type"`
	Subject  map[string]json.RawMessage `json:"subject"`
	Data     map[string]json.RawMessage `json:"data"`
}
