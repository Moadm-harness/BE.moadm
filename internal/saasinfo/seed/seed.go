package seed

import (
	"io/fs"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

const Dir = "data"

func Load(fsys fs.FS, now time.Time) ([]saasinfo.Provider, error) {
	return nil, nil
}

func NormalizeURL(raw string) (string, error) {
	return "", nil
}
