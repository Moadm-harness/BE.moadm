package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	defaultLimit = 50
	maxLimit     = 100

	maxTags           = 10
	maxAWSTagKeyLen   = 128
	maxAWSTagValueLen = 256
	maxShownKeyLen    = 64
)

var (
	regionPattern        = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)
	gcpRegionPattern     = regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+$`)
	gcpLabelKeyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	gcpLabelValuePattern = regexp.MustCompile(`^[a-z0-9_-]{0,63}$`)
)

type toolArgs struct {
	alias  string
	region string
	id     string
	tags   map[string]string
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
	if a.region, err = stringField(fields, "region"); err != nil || !providers[def.provider].region.MatchString(a.region) {
		return toolArgs{}, errors.New("region is required and must be " + providers[def.provider].regionExample)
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
	case idArgs, tagArgs:
		if a.id, err = stringField(fields, "id"); err != nil || !def.idPattern.MatchString(a.id) {
			return toolArgs{}, errors.New("id is required and must be a valid identifier for " + def.name)
		}
		if def.args == tagArgs {
			if a.tags, err = tagsField(fields, def.provider); err != nil {
				return toolArgs{}, err
			}
		}
	}
	return a, nil
}

// Why: a null value would read as "delete this key", which the tools never do, so it is rejected like a non-string.
func tagsField(fields map[string]json.RawMessage, provider string) (map[string]string, error) {
	p := providers[provider]
	raw, ok := fields[p.tagField]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s is required: an object of 1 to %d key-value pairs", p.tagField, maxTags)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, fmt.Errorf("%s must be an object of string values", p.tagField)
	}
	if len(values) == 0 || len(values) > maxTags {
		return nil, fmt.Errorf("%s must have 1 to %d keys, got %d", p.tagField, maxTags, len(values))
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		var s string
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) || json.Unmarshal(v, &s) != nil {
			return nil, fmt.Errorf("%s value of key %q must be a string; null is not allowed because a key cannot be deleted", p.tagField, shownKey(k))
		}
		if err := p.checkTag(k, s); err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, nil
}

func checkAWSTag(k, v string) error {
	switch {
	case k == "" || utf8.RuneCountInString(k) > maxAWSTagKeyLen:
		return fmt.Errorf("tag key %q must be 1 to %d characters", shownKey(k), maxAWSTagKeyLen)
	case strings.HasPrefix(strings.ToLower(k), "aws:"):
		return fmt.Errorf("tag key %q must not start with aws: (reserved by AWS)", shownKey(k))
	case utf8.RuneCountInString(v) > maxAWSTagValueLen:
		return fmt.Errorf("tag value of key %q must be at most %d characters", shownKey(k), maxAWSTagValueLen)
	}
	return nil
}

func checkGCPLabel(k, v string) error {
	switch {
	case !gcpLabelKeyPattern.MatchString(k):
		return fmt.Errorf("label key %q must start with a lowercase letter and have 1 to 63 lowercase letters, digits, _ or -", shownKey(k))
	case !gcpLabelValuePattern.MatchString(v):
		return fmt.Errorf("label value of key %q must have at most 63 lowercase letters, digits, _ or -", shownKey(k))
	}
	return nil
}

func shownKey(k string) string {
	if utf8.RuneCountInString(k) <= maxShownKeyLen {
		return k
	}
	return string([]rune(k)[:maxShownKeyLen]) + "..."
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
