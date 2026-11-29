package mcpserver

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxCursorLength = 4096

var errBadCursor = errors.New("cursor is invalid or belongs to another call; call the tool again without a cursor")

// Why: Strict rejects non-zero padding bits, so every character change of a cursor changes its bytes.
var cursorEncoding = base64.RawURLEncoding.Strict()

type cursorState struct {
	Token string `json:"t"`
	Skip  int    `json:"s"`
}

type parsedCursor struct {
	payload string
	sig     []byte
	state   cursorState
}

// Why: a cursor is valid only for the same tool, user, credential row and region it was issued for.
type cursorBinding struct {
	tool, userID, credentialID, region string
}

type cursorSigner struct {
	key []byte
}

func parseCursor(raw string) (parsedCursor, error) {
	payload, sigText, ok := strings.Cut(raw, ".")
	if !ok || payload == "" || len(raw) > maxCursorLength {
		return parsedCursor{}, errBadCursor
	}
	sig, err := cursorEncoding.DecodeString(sigText)
	if err != nil || len(sig) != sha256.Size {
		return parsedCursor{}, errBadCursor
	}
	data, err := cursorEncoding.DecodeString(payload)
	if err != nil {
		return parsedCursor{}, errBadCursor
	}
	var st cursorState
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&st); err != nil || st.Skip < 0 {
		return parsedCursor{}, errBadCursor
	}
	return parsedCursor{payload: payload, sig: sig, state: st}, nil
}

func (c cursorSigner) mac(b cursorBinding, payload string) []byte {
	h := hmac.New(sha256.New, c.key)
	for _, part := range []string{b.tool, b.userID, b.credentialID, b.region, payload} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return h.Sum(nil)
}

func (c cursorSigner) encode(b cursorBinding, next cloud.PageNext) string {
	data, _ := json.Marshal(cursorState{Token: next.Token, Skip: next.Skip})
	payload := cursorEncoding.EncodeToString(data)
	return payload + "." + cursorEncoding.EncodeToString(c.mac(b, payload))
}

func (c cursorSigner) verify(b cursorBinding, p parsedCursor) bool {
	return hmac.Equal(p.sig, c.mac(b, p.payload))
}
