package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"regexp"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	defaultLimit = 50
	maxLimit     = 100
)

var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)

type toolArgs struct {
	alias  string
	region string
	id     string
	page   cloud.PageReq
	cursor *parsedCursor
}

// Why: arguments are parsed by hand, not by the SDK schema, so that every violation is an isError result.
func parseArgs(def toolDef, raw json.RawMessage) (toolArgs, error) {
	fields := map[string]json.RawMessage{}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return toolArgs{}, errors.New("arguments must be a JSON object")
		}
	}
	var a toolArgs
	var err error
	if a.alias, err = stringField(fields, "credential_alias"); err != nil || a.alias == "" {
		return toolArgs{}, errors.New("credential_alias is required")
	}
	if a.region, err = stringField(fields, "region"); err != nil || !regionPattern.MatchString(a.region) {
		return toolArgs{}, errors.New("region is required and must be an AWS region such as ap-northeast-2")
	}
	switch def.args {
	case listArgs:
		if a.page.Limit, err = limitField(fields); err != nil {
			return toolArgs{}, err
		}
		cursor, err := stringField(fields, "cursor")
		if err != nil {
			return toolArgs{}, errBadCursor
		}
		if cursor != "" {
			p, err := parseCursor(cursor)
			if err != nil {
				return toolArgs{}, err
			}
			a.cursor = &p
		}
	case idArgs:
		if a.id, err = stringField(fields, "id"); err != nil || !def.idPattern.MatchString(a.id) {
			return toolArgs{}, errors.New("id is required and must be a valid identifier for " + def.name)
		}
	}
	return a, nil
}

func stringField(fields map[string]json.RawMessage, name string) (string, error) {
	raw, ok := fields[name]
	if !ok || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", errors.New(name + " must be a string")
	}
	return s, nil
}

func limitField(fields map[string]json.RawMessage) (int, error) {
	raw, ok := fields["limit"]
	if !ok || bytes.Equal(raw, []byte("null")) {
		return defaultLimit, nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || f != math.Trunc(f) || f < 1 || f > maxLimit {
		return 0, errors.New("limit must be an integer from 1 to 100")
	}
	return int(f), nil
}
