package guesttime

import (
	"testing"
	"time"
)

func TestSleepAndShutdown(t *testing.T) {
	stop := make(chan struct{})
	if Sleep(time.Millisecond, stop) {
		t.Fatal("timer fired as shutdown")
	}
	go func() {
		time.Sleep(time.Millisecond)
		close(stop)
	}()
	if !Sleep(time.Hour, stop) || !Sleep(time.Hour, stop) {
		t.Fatal("a stopped session must wake all sleepers")
	}
}
