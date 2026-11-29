package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const (
	kitColumns            = `id, account_id, name, tool, survey_version, answers_json, composition_json, version, created_at, updated_at`
	snapshotSchemaVersion = 1
)

// KitRepository stores kits and their composition snapshots in SQLite.
type KitRepository struct {
	db *sql.DB
}

// NewKitRepository returns a repository backed by db.
func NewKitRepository(db *sql.DB) *KitRepository {
	return &KitRepository{db: db}
}

// Insert stores k unless its account already has limit kits, which gives kit.ErrLimitExceeded.
func (r *KitRepository) Insert(ctx context.Context, k kit.Kit, limit int) error {
	answersJSON, compositionJSON, err := encodeContent(k.Answers, k.Composition)
	if err != nil {
		return err
	}
	// Why: the count and the insert are one statement, so two concurrent saves cannot both pass the limit.
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO kits (`+kitColumns+`)
		 SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		 WHERE (SELECT COUNT(*) FROM kits WHERE account_id = ?) < ?`,
		k.ID, k.AccountID, k.Name, k.Composition.Tool, k.Composition.SurveyVersion, answersJSON, compositionJSON,
		k.Version, clock.Format(k.CreatedAt), clock.Format(k.UpdatedAt), k.AccountID, limit)
	if err != nil {
		return fmt.Errorf("insert kit: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("insert kit rows: %w", err)
	}
	if n == 0 {
		return kit.ErrLimitExceeded
	}
	return nil
}

// FindByIDAndAccount returns the kit only when accountID owns it, otherwise kit.ErrNotFound.
func (r *KitRepository) FindByIDAndAccount(ctx context.Context, id, accountID string) (kit.Kit, error) {
	return scanKit(r.db.QueryRowContext(ctx,
		`SELECT `+kitColumns+` FROM kits WHERE id = ? AND account_id = ?`, id, accountID))
}

// ListByAccount returns the account's kits, newest first.
func (r *KitRepository) ListByAccount(ctx context.Context, accountID string) ([]kit.Summary, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, name, tool, version, json_array_length(composition_json, '$.fragments'), created_at, updated_at
		 FROM kits WHERE account_id = ? ORDER BY created_at DESC, rowid DESC`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list kits: %w", err)
	}
	defer rows.Close()
	out := []kit.Summary{}
	for rows.Next() {
		var s kit.Summary
		var created, updated string
		if err := rows.Scan(&s.ID, &s.Name, &s.Tool, &s.Version, &s.FragmentCount, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan kit summary: %w", err)
		}
		if s.CreatedAt, err = parseTime("kits.created_at", created); err != nil {
			return nil, err
		}
		if s.UpdatedAt, err = parseTime("kits.updated_at", updated); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate kits: %w", err)
	}
	return out, nil
}

// Update applies ch to the kit owned by accountID in one statement and returns the new row.
func (r *KitRepository) Update(ctx context.Context, id, accountID string, ch kit.Changes) (kit.Kit, error) {
	var name, answersJSON, compositionJSON, tool, surveyVersion any
	versionStep := 0
	if ch.Name != nil {
		name = *ch.Name
	}
	if ch.Composition != nil {
		a, c, err := encodeContent(ch.Answers, *ch.Composition)
		if err != nil {
			return kit.Kit{}, err
		}
		answersJSON, compositionJSON = a, c
		tool, surveyVersion = ch.Composition.Tool, ch.Composition.SurveyVersion
		versionStep = 1
	}
	return scanKit(r.db.QueryRowContext(ctx,
		`UPDATE kits SET
		     name = COALESCE(?, name),
		     answers_json = COALESCE(?, answers_json),
		     composition_json = COALESCE(?, composition_json),
		     tool = COALESCE(?, tool),
		     survey_version = COALESCE(?, survey_version),
		     version = version + ?,
		     updated_at = ?
		 WHERE id = ? AND account_id = ?
		 RETURNING `+kitColumns,
		name, answersJSON, compositionJSON, tool, surveyVersion, versionStep, clock.Format(ch.UpdatedAt), id, accountID))
}

// Delete removes the kit owned by accountID, otherwise kit.ErrNotFound.
func (r *KitRepository) Delete(ctx context.Context, id, accountID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM kits WHERE id = ? AND account_id = ?`, id, accountID)
	if err != nil {
		return fmt.Errorf("delete kit: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete kit rows: %w", err)
	}
	if n == 0 {
		return kit.ErrNotFound
	}
	return nil
}

func scanKit(row rowScanner) (kit.Kit, error) {
	var k kit.Kit
	var answersJSON, compositionJSON, created, updated string
	err := row.Scan(&k.ID, &k.AccountID, &k.Name, &k.Composition.Tool, &k.Composition.SurveyVersion,
		&answersJSON, &compositionJSON, &k.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return kit.Kit{}, kit.ErrNotFound
	}
	if err != nil {
		return kit.Kit{}, fmt.Errorf("select kit: %w", err)
	}
	if err := json.Unmarshal([]byte(answersJSON), &k.Answers); err != nil {
		return kit.Kit{}, fmt.Errorf("decode kits.answers_json: %w", err)
	}
	if err := decodeSnapshot(compositionJSON, &k.Composition); err != nil {
		return kit.Kit{}, err
	}
	if k.CreatedAt, err = parseTime("kits.created_at", created); err != nil {
		return kit.Kit{}, err
	}
	if k.UpdatedAt, err = parseTime("kits.updated_at", updated); err != nil {
		return kit.Kit{}, err
	}
	return k, nil
}

type snapshot struct {
	SchemaVersion int                `json:"schemaVersion"`
	Fragments     []snapshotFragment `json:"fragments"`
	AppliedRules  []snapshotRule     `json:"appliedRules"`
	Warnings      []string           `json:"warnings"`
	// Why: kits saved before plugin matching have no plugins key. It decodes to an empty list, so the schema version stays 1.
	Plugins         []snapshotPlugin `json:"plugins"`
	InstallCommands []string         `json:"installCommands"`
}

type snapshotPlugin struct {
	ID          string   `json:"id"`
	Marketplace string   `json:"marketplace"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Matched     []string `json:"matched"`
	RequiredBy  string   `json:"requiredBy,omitempty"`
}

type snapshotFragment struct {
	ID          string           `json:"id"`
	Category    string           `json:"category"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Mode        string           `json:"mode"`
	Reasons     []snapshotReason `json:"reasons"`
}

type snapshotReason struct {
	QuestionID string `json:"questionId,omitempty"`
	OptionID   string `json:"optionId,omitempty"`
	RuleID     string `json:"ruleId,omitempty"`
}

type snapshotRule struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

func encodeContent(answers survey.Answers, c survey.Composition) (string, string, error) {
	a, err := json.Marshal(answers)
	if err != nil {
		return "", "", fmt.Errorf("encode answers: %w", err)
	}
	snap := snapshot{SchemaVersion: snapshotSchemaVersion, Fragments: []snapshotFragment{}, AppliedRules: []snapshotRule{}, Warnings: append([]string{}, c.Warnings...),
		Plugins: []snapshotPlugin{}, InstallCommands: append([]string{}, c.InstallCommands...)}
	for _, p := range c.Plugins {
		snap.Plugins = append(snap.Plugins, snapshotPlugin{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description, Matched: append([]string{}, p.Matched...), RequiredBy: p.RequiredBy})
	}
	for _, f := range c.Fragments {
		sf := snapshotFragment{ID: f.ID, Category: f.Category, Name: f.Name, Description: f.Description, Mode: f.Mode, Reasons: []snapshotReason{}}
		for _, r := range f.Reasons {
			sf.Reasons = append(sf.Reasons, snapshotReason(r))
		}
		snap.Fragments = append(snap.Fragments, sf)
	}
	for _, r := range c.AppliedRules {
		snap.AppliedRules = append(snap.AppliedRules, snapshotRule(r))
	}
	s, err := json.Marshal(snap)
	if err != nil {
		return "", "", fmt.Errorf("encode composition: %w", err)
	}
	return string(a), string(s), nil
}

func decodeSnapshot(data string, c *survey.Composition) error {
	var snap snapshot
	if err := json.Unmarshal([]byte(data), &snap); err != nil {
		return fmt.Errorf("decode kits.composition_json: %w", err)
	}
	if snap.SchemaVersion != snapshotSchemaVersion {
		return fmt.Errorf("decode kits.composition_json: unknown schemaVersion %d", snap.SchemaVersion)
	}
	c.Fragments = make([]survey.ComposedFragment, 0, len(snap.Fragments))
	for _, f := range snap.Fragments {
		cf := survey.ComposedFragment{
			FragmentView: survey.FragmentView{ID: f.ID, Category: f.Category, Name: f.Name, Description: f.Description, Mode: f.Mode},
			Reasons:      make([]survey.Reason, 0, len(f.Reasons)),
		}
		for _, r := range f.Reasons {
			cf.Reasons = append(cf.Reasons, survey.Reason(r))
		}
		c.Fragments = append(c.Fragments, cf)
	}
	c.AppliedRules = make([]survey.AppliedRule, 0, len(snap.AppliedRules))
	for _, r := range snap.AppliedRules {
		c.AppliedRules = append(c.AppliedRules, survey.AppliedRule(r))
	}
	c.Warnings = append([]string{}, snap.Warnings...)
	c.Plugins = make([]survey.ComposedPlugin, 0, len(snap.Plugins))
	for _, p := range snap.Plugins {
		c.Plugins = append(c.Plugins, survey.ComposedPlugin{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description, Matched: append([]string{}, p.Matched...), RequiredBy: p.RequiredBy})
	}
	c.InstallCommands = append([]string{}, snap.InstallCommands...)
	return nil
}
