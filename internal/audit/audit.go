package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	fileName = "access.log"
	dirPerm  = 0o700
	filePerm = 0o600
)

// Entry is one access record. It never holds a secret value or a password.
type Entry struct {
	Time    time.Time
	Action  string
	Names   []string
	Channel string
	Result  string
}

// Logger writes access records.
type Logger interface {
	Write(e Entry) error
}

// NewFileLogger returns a Logger that appends JSON lines to access.log in dir.
func NewFileLogger(dir string) Logger {
	return &fileLogger{dir: dir}
}

type fileLogger struct {
	mu  sync.Mutex
	dir string
}

type line struct {
	Time    string   `json:"time"`
	Action  string   `json:"action"`
	Names   []string `json:"names"`
	Channel string   `json:"channel"`
	Result  string   `json:"result"`
}

func (l *fileLogger) Write(e Entry) error {
	names := e.Names
	if names == nil {
		names = []string{}
	}
	b, err := json.Marshal(line{
		Time:    e.Time.UTC().Format(time.RFC3339),
		Action:  e.Action,
		Names:   names,
		Channel: e.Channel,
		Result:  e.Result,
	})
	if err != nil {
		return fmt.Errorf("접근 기록 만들기 실패: %w", err)
	}
	b = append(b, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.dir, dirPerm); err != nil {
		return fmt.Errorf("접근 기록 폴더 만들기 실패: %w", err)
	}
	// Why: open and close per line, so another process appending to the same log never interleaves a line.
	f, err := os.OpenFile(filepath.Join(l.dir, fileName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, filePerm)
	if err != nil {
		return fmt.Errorf("접근 기록 열기 실패: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return fmt.Errorf("접근 기록 쓰기 실패: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("접근 기록 닫기 실패: %w", err)
	}
	return nil
}
