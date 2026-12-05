package main

import "strings"

type heldStopList struct {
	Comment string     `json:"_comment"`
	Stops   []heldStop `json:"stops"`
}

// holds says a run is a checked stop: a both-stop at a listed path where each backend's stderr is that row's exactly,
// once the row's {root} is the checkout the run judged, root. A listed path alone isn't enough, so a stop whose
// message changes, on either backend, disagrees until its row, and its test, are changed with it.
func (list heldStopList) holds(path, root string, node, javascript, native observation) bool {
	if !bothStop(node, javascript, native) {
		return false
	}
	for _, stop := range list.Stops {
		if stop.Path == path {
			stderr := strings.ReplaceAll(stop.Stderr, "{root}", root)
			return stderr == native.Stderr && stderr == javascript.Stderr
		}
	}
	return false
}
