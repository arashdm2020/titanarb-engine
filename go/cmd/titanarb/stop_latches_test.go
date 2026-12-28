package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStopLatchFailureIsFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stops.json")
	j, initial, err := openStopLatches(path)
	if err != nil {
		t.Fatal(err)
	}
	c := &chainControls{stopJournal: j, latches: initial}
	if err = os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	stopped := false
	if err = c.changeStop(1, true, func() error { stopped = true; return nil }); err == nil || !stopped || !c.latches.Chains["1"] {
		t.Fatal("failed persistence did not retain the stop")
	}
	resumed := false
	if err = c.changeStop(1, false, func() error { resumed = true; return nil }); err == nil || resumed || !c.latches.Chains["1"] {
		t.Fatal("failed persistence released the stop")
	}
	if _, _, err = openStopLatches(path); err == nil {
		t.Fatal("corrupt stop journal accepted")
	}
}
