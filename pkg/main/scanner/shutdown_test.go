package scanner

import (
	"testing"
	"time"
)

func resetFileOps(t *testing.T) {
	t.Helper()

	reset := func() {
		fileOps.mu.Lock()
		fileOps.active, fileOps.closing, fileOps.idle = 0, false, nil
		fileOps.mu.Unlock()
	}

	reset()
	t.Cleanup(reset)
}

func TestWaitFileOperations(t *testing.T) {
	resetFileOps(t)

	end, ok := BeginFileOperation()
	if !ok {
		t.Fatal("BeginFileOperation refused before shutdown")
	}

	StopFileOperations()

	if _, ok := BeginFileOperation(); ok {
		t.Fatal("BeginFileOperation accepted a new operation after StopFileOperations")
	}

	// A move inside the running operation still goes ahead.
	release := holdFileOperation()

	done := make(chan bool, 1)

	go func() { done <- WaitFileOperations(5 * time.Second) }()

	select {
	case <-done:
		t.Fatal("WaitFileOperations returned while operations were running")
	case <-time.After(50 * time.Millisecond):
	}

	release()
	end()
	end() // a second call must not count twice

	select {
	case finished := <-done:
		if !finished {
			t.Fatal("WaitFileOperations reported a timeout")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitFileOperations did not return after the last operation ended")
	}

	fileOps.mu.Lock()
	active := fileOps.active
	fileOps.mu.Unlock()

	if active != 0 {
		t.Fatalf("active = %d after all operations ended, want 0", active)
	}
}

func TestWaitFileOperationsTimeout(t *testing.T) {
	resetFileOps(t)

	end, _ := BeginFileOperation()
	defer end()

	if WaitFileOperations(20 * time.Millisecond) {
		t.Fatal("WaitFileOperations reported success while an operation was running")
	}
}

func TestWaitFileOperationsIdle(t *testing.T) {
	resetFileOps(t)

	if !WaitFileOperations(time.Millisecond) {
		t.Fatal("WaitFileOperations without operations should return true")
	}
}
