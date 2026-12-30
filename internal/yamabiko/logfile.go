// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/logs"
)

// logFile is the log on disk. A yamabiko the panel started, or the system,
// has no console: what it said last is here when it is gone, and what the
// runtime says of a crash. At maxLogFile it begins again, and the one before
// is kept beside it as NAME.old.
type logFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

var maxLogFile int64 = 1 << 20

func openLogFile(path string) (*logFile, error) {
	l := &logFile{path: path}
	return l, l.open()
}

func (l *logFile) open() error {
	_, err := os.Lstat(l.path)
	made := err != nil
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|conf.NoFollow, 0o600)
	if err != nil {
		return err
	}
	if made && !conf.LikeOwner(f, l.path+".old") { // the panel reads it, and has the user's rights
		conf.LikeOwner(f, filepath.Dir(l.path))
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, fi.Size()
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	return nil
}

func (l *logFile) close() {
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{}) // which had a handle of its own on it
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

// Write never fails: a disk that is full takes nothing from the other places
// the log goes to.
func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(p)) > maxLogFile {
		l.close()
		_ = os.Rename(l.path, l.path+".old")
		_ = l.open()
	}
	if l.f != nil {
		n, _ := l.f.Write(p)
		l.size += int64(n)
	}
	return len(p), nil
}

// coreLog is what main points the log package at; the control plane serves it. Log is for a program
// that yamabiko is a part of to do the same.
var (
	coreLog = logs.New(1000)
	Log     = coreLog
)

// logOutput is where the log goes: the ring GET /logs serves, the file if
// there is one (nil: none), then stderr. That comes last: a yamabiko started
// without a console (the panel starts one detached) has none, and a write
// there fails, which stops the rest of a MultiWriter.
func logOutput(file *logFile, stderr io.Writer) io.Writer {
	if file == nil {
		return io.MultiWriter(coreLog, stderr)
	}
	return io.MultiWriter(coreLog, file, stderr)
}
