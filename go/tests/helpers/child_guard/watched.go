package child_guard

import (
	"io"
	"time"
)

type watched struct {
	destination io.Writer
	activity    *activity
}

func (watched *watched) Write(data []byte) (int, error) {
	if len(data) > 0 {
		watched.activity.Lock()
		watched.activity.last = time.Now()
		watched.activity.seen = true
		watched.activity.Unlock()
		select {
		case watched.activity.progress <- struct{}{}:
		default:
		}
	}
	return watched.destination.Write(data)
}
