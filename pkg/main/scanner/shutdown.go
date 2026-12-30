package scanner

import (
	"strconv"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// fileOps counts file operations a shutdown must let finish: an import cut
// off half way leaves a staging file in the library, an audiobook split
// between the download and the library folder, and moved files without
// their database rows. A cancelled job's context does not stop a copy, but
// the process exit does.
var fileOps struct {
	mu      sync.Mutex
	active  int
	closing bool
	idle    chan struct{} // closed when active drops to 0 after closing
}

// BeginFileOperation marks the start of a file operation that shutdown waits
// for, until the returned end is called. It refuses (ok false) once
// StopFileOperations has run, so nothing new starts while the program stops.
func BeginFileOperation() (end func(), ok bool) {
	fileOps.mu.Lock()
	defer fileOps.mu.Unlock()

	if fileOps.closing {
		return func() {}, false
	}

	fileOps.active++

	return sync.OnceFunc(endFileOperation), true
}

// holdFileOperation is BeginFileOperation without the refusal: a move that a
// job reaches during shutdown is part of an operation that already began.
func holdFileOperation() func() {
	fileOps.mu.Lock()
	defer fileOps.mu.Unlock()

	fileOps.active++

	return endFileOperation
}

func endFileOperation() {
	fileOps.mu.Lock()
	defer fileOps.mu.Unlock()

	fileOps.active--
	if fileOps.active == 0 && fileOps.closing && fileOps.idle != nil {
		close(fileOps.idle)
		fileOps.idle = nil
	}
}

// StopFileOperations makes BeginFileOperation refuse from now on. Call it as
// the first step of shutdown, then WaitFileOperations once the jobs are told
// to stop.
func StopFileOperations() {
	fileOps.mu.Lock()
	defer fileOps.mu.Unlock()

	fileOps.closing = true
}

// WaitFileOperations blocks until no file operation is running, or max has
// passed. It reports whether all finished.
func WaitFileOperations(maxWait time.Duration) bool {
	fileOps.mu.Lock()
	fileOps.closing = true

	if fileOps.active == 0 {
		fileOps.mu.Unlock()

		return true
	}

	if fileOps.idle == nil {
		fileOps.idle = make(chan struct{})
	}

	idle := fileOps.idle
	n := fileOps.active
	fileOps.mu.Unlock()

	logger.Logtype("info", 0).
		Int("running", n).
		Msg(logger.JoinStrings(
			"Waiting for file moves to finish before exiting. Docker kills the container after its stop timeout (10 s unless --stop-timeout is set), max wait ",
			strconv.Itoa(int(maxWait/time.Second)),
			" s",
		))

	timer := time.NewTimer(maxWait)
	defer timer.Stop()

	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-idle:
			logger.Logtype("info", 0).Msg("File moves finished")

			return true
		case <-tick.C:
			fileOps.mu.Lock()
			n = fileOps.active
			fileOps.mu.Unlock()

			logger.Logtype("info", 0).Int("running", n).Msg("Still waiting for file moves")
		case <-timer.C:
			logger.Logtype("warn", 0).Msg("File moves still running at exit")

			return false
		}
	}
}
