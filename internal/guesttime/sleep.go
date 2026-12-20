//go:build !js

package guesttime

import "time"

// Sleep waits for elapsed guest time or shutdown, returning true on shutdown.
func Sleep(d time.Duration, stop <-chan struct{}) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return false
	case <-stop:
		return true
	}
}
