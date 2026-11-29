package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/Moadm-harness/BE.moadm/internal/contract"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const utf8BOM = "\xef\xbb\xbf"

// Why: BOM 3 + value + "\r\n" 2 + 1 byte, so reading the whole limit proves the input is too long instead of cutting it.
const stdinLimit = len(utf8BOM) + contract.MaxValueBytes + 2 + 1

// ReadSecretFrom returns a reader of one secret value from stdin.
func ReadSecretFrom(stdin *os.File) func() (string, error) {
	return func() (string, error) {
		if fd, ok := terminalFD(stdin); ok {
			return readHidden(fd)
		}
		return readPiped(stdin)
	}
}

func terminalFD(f *os.File) (int, bool) {
	fd := f.Fd()
	if fd > uintptr(^uint(0)>>1) {
		return 0, false
	}
	n := int(fd)
	return n, term.IsTerminal(n)
}

func readHidden(fd int) (string, error) {
	_, _ = fmt.Fprint(os.Stderr, "> ")
	b, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("숨김 입력 읽기 실패: %w", err)
	}
	v := string(b)
	if !contract.ValidValue(v) {
		return "", vault.ErrInvalidValue
	}
	return v, nil
}

func readPiped(r io.Reader) (string, error) {
	buf := make([]byte, stdinLimit)
	n, err := io.ReadFull(r, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("stdin 읽기 실패: %w", err)
	}
	if n == stdinLimit {
		return "", vault.ErrInvalidValue
	}
	b := bytes.TrimPrefix(buf[:n], []byte(utf8BOM))
	if bytes.HasSuffix(b, []byte("\r\n")) {
		b = b[:len(b)-2]
	} else if bytes.HasSuffix(b, []byte("\n")) {
		b = b[:len(b)-1]
	}
	v := string(b)
	if !contract.ValidValue(v) {
		return "", vault.ErrInvalidValue
	}
	return v, nil
}
