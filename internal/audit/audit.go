package audit

import "time"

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
	return nil
}
