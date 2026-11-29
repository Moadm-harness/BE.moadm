package rest

import (
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

type credentialsRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

type signupResponse struct {
	AccountID             string `json:"accountId"`
	Email                 string `json:"email"`
	VerificationEmailSent bool   `json:"verificationEmailSent"`
}

type verifyEmailRequest struct {
	Token *string `json:"token"`
}

type verifyEmailResponse struct {
	Verified bool `json:"verified"`
}

type resendVerificationRequest struct {
	Email *string `json:"email"`
}

type loginResponse struct {
	AccessToken string `json:"accessToken"`
	TokenType   string `json:"tokenType"`
	ExpiresIn   int    `json:"expiresIn"`
}

type previewRequest struct {
	Answers map[string][]string `json:"answers"`
}

type kitRequest struct {
	Name    *string             `json:"name"`
	Answers map[string][]string `json:"answers"`
}

type surveyResponse struct {
	Version        string             `json:"version"`
	ToolQuestionID string             `json:"toolQuestionId"`
	Questions      []questionResponse `json:"questions"`
}

type questionResponse struct {
	ID       string           `json:"id"`
	Category string           `json:"category"`
	Text     string           `json:"text"`
	Type     string           `json:"type"`
	Required bool             `json:"required"`
	ShowIf   *showIfResponse  `json:"showIf,omitempty"`
	Options  []optionResponse `json:"options"`
}

type showIfResponse struct {
	QuestionID string   `json:"questionId"`
	AnyOf      []string `json:"anyOf"`
}

type optionResponse struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type compositionResponse struct {
	Tool          string             `json:"tool"`
	SurveyVersion string             `json:"surveyVersion"`
	Fragments     []fragmentResponse `json:"fragments"`
	AppliedRules  []ruleResponse     `json:"appliedRules"`
	Warnings      []string           `json:"warnings"`
	// Plugins are Claude Code plugins that match the answers. They are empty for other tools.
	Plugins         []pluginResponse `json:"plugins"`
	InstallCommands []string         `json:"installCommands"`
}

type pluginResponse struct {
	ID          string   `json:"id"`
	Marketplace string   `json:"marketplace"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Matched     []string `json:"matched"`
	RequiredBy  string   `json:"requiredBy,omitempty"`
}

type fragmentResponse struct {
	ID          string           `json:"id"`
	Category    string           `json:"category"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Mode        string           `json:"mode"`
	Reasons     []reasonResponse `json:"reasons"`
}

type reasonResponse struct {
	QuestionID string `json:"questionId,omitempty"`
	OptionID   string `json:"optionId,omitempty"`
	RuleID     string `json:"ruleId,omitempty"`
}

type ruleResponse struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type kitResponse struct {
	KitID     string `json:"kitId"`
	Name      string `json:"name"`
	Version   int    `json:"version"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	compositionResponse
}

type kitListResponse struct {
	Kits []kitSummaryResponse `json:"kits"`
}

type kitSummaryResponse struct {
	KitID         string `json:"kitId"`
	Name          string `json:"name"`
	Tool          string `json:"tool"`
	Version       int    `json:"version"`
	FragmentCount int    `json:"fragmentCount"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type connectionResponse struct {
	ManifestURL string `json:"manifestUrl"`
	AccountKey  string `json:"accountKey"`
	KeyPrefix   string `json:"keyPrefix"`
	Command     string `json:"command"`
	Prompt      string `json:"prompt"`
}

type keyStatusResponse struct {
	Exists    bool   `json:"exists"`
	KeyPrefix string `json:"keyPrefix,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

type issuedKeyResponse struct {
	AccountKey string `json:"accountKey"`
	KeyPrefix  string `json:"keyPrefix"`
	CreatedAt  string `json:"createdAt"`
}

type remoteResponse struct {
	KitID         string                   `json:"kitId"`
	Name          string                   `json:"name"`
	Tool          string                   `json:"tool"`
	Version       int                      `json:"version"`
	SurveyVersion string                   `json:"surveyVersion"`
	UpdatedAt     string                   `json:"updatedAt"`
	Fragments     []remoteFragmentResponse `json:"fragments"`
	Warnings      []string                 `json:"warnings"`
	// Plugins and InstallCommands are read through the current plugin catalog.
	Plugins         []remotePluginResponse `json:"plugins"`
	InstallCommands []string               `json:"installCommands"`
}

type remotePluginResponse struct {
	ID          string `json:"id"`
	Marketplace string `json:"marketplace"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type remoteFragmentResponse struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Instruction string `json:"instruction"`
}

type plansResponse struct {
	Plans []planResponse `json:"plans"`
}

type planResponse struct {
	Code     string          `json:"code"`
	Name     string          `json:"name"`
	Products []string        `json:"products"`
	Prices   []priceResponse `json:"prices"`
}

type priceResponse struct {
	Interval      string `json:"interval"`
	PaddlePriceID string `json:"paddlePriceId"`
}

type intervalRequest struct {
	Interval *string `json:"interval"`
}

type subscriptionEnvelope struct {
	Subscription *subscriptionResponse `json:"subscription"`
}

type subscriptionResponse struct {
	Status           string                   `json:"status"`
	PlanCode         string                   `json:"planCode"`
	Interval         string                   `json:"interval"`
	CurrentPeriodEnd *string                  `json:"currentPeriodEnd"`
	ScheduledChange  *scheduledChangeResponse `json:"scheduledChange"`
}

type scheduledChangeResponse struct {
	Action      string `json:"action"`
	EffectiveAt string `json:"effectiveAt"`
}

type entitlementsResponse struct {
	Products []string `json:"products"`
}

type presetPatchRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	PriceKrw    *int64  `json:"priceKrw"`
	Listed      *bool   `json:"listed"`
}

type rejectRequest struct {
	Reason *string `json:"reason"`
}

type presetResponse struct {
	PresetID    string `json:"presetId"`
	SellerID    string `json:"sellerId"`
	Title       string `json:"title"`
	Description string `json:"description"`
	PriceKrw    int64  `json:"priceKrw"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type latestVersionResponse struct {
	VersionID    string  `json:"versionId"`
	Status       string  `json:"status"`
	RejectReason *string `json:"rejectReason"`
	SourceType   string  `json:"sourceType"`
	CreatedAt    string  `json:"createdAt"`
}

type myPresetResponse struct {
	presetResponse
	Listed            bool                  `json:"listed"`
	ApprovedVersionID *string               `json:"approvedVersionId"`
	LatestVersion     latestVersionResponse `json:"latestVersion"`
}

type versionResponse struct {
	VersionID    string  `json:"versionId"`
	PresetID     string  `json:"presetId"`
	SourceType   string  `json:"sourceType"`
	RepoURL      *string `json:"repoUrl"`
	RepoRef      *string `json:"repoRef"`
	FileSize     int64   `json:"fileSize"`
	SHA256       string  `json:"sha256"`
	Status       string  `json:"status"`
	RejectReason *string `json:"rejectReason"`
	CreatedAt    string  `json:"createdAt"`
}

type presetListResponse struct {
	Presets    []presetResponse `json:"presets"`
	NextCursor *string          `json:"nextCursor"`
}

type myPresetListResponse struct {
	Presets    []myPresetResponse `json:"presets"`
	NextCursor *string            `json:"nextCursor"`
}

type versionListResponse struct {
	Versions   []versionResponse `json:"versions"`
	NextCursor *string           `json:"nextCursor"`
}

type purchaseResponse struct {
	PurchaseID          string  `json:"purchaseId"`
	PresetID            string  `json:"presetId"`
	AmountKrw           int64   `json:"amountKrw"`
	Status              string  `json:"status"`
	PaddleTransactionID *string `json:"paddleTransactionId"`
	CreatedAt           string  `json:"createdAt"`
}

type purchaseListResponse struct {
	Purchases  []purchaseResponse `json:"purchases"`
	NextCursor *string            `json:"nextCursor"`
}

func answersFrom(raw map[string][]string) (survey.Answers, error) {
	if raw == nil {
		return nil, httpx.ErrInvalidRequest
	}
	for _, picked := range raw {
		// Why: encoding/json leaves a JSON null as a nil slice and [] as an empty one; null is not an answer.
		if picked == nil {
			return nil, httpx.ErrInvalidRequest
		}
	}
	return survey.Answers(raw), nil
}

func kitIDFrom(r *http.Request) (string, error) {
	id := r.PathValue("kitId")
	if !token.IsUUID(id) {
		return "", kit.ErrNotFound
	}
	return id, nil
}

func presetIDFrom(r *http.Request) (string, error) {
	id := r.PathValue("presetId")
	if !token.IsUUID(id) {
		return "", preset.ErrNotFound
	}
	return id, nil
}

func versionIDFrom(r *http.Request) (string, error) {
	id := r.PathValue("versionId")
	if !token.IsUUID(id) {
		return "", preset.ErrVersionNotFound
	}
	return id, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toPresetResponse(p preset.Preset) presetResponse {
	return presetResponse{
		PresetID:    p.ID,
		SellerID:    p.SellerID,
		Title:       p.Title,
		Description: p.Description,
		PriceKrw:    p.PriceKrw,
		CreatedAt:   clock.Format(p.CreatedAt),
		UpdatedAt:   clock.Format(p.UpdatedAt),
	}
}

func toMyPresetResponse(d preset.Detail) myPresetResponse {
	return myPresetResponse{
		presetResponse:    toPresetResponse(d.Preset),
		Listed:            d.Listed,
		ApprovedVersionID: optional(d.ApprovedVersionID),
		LatestVersion: latestVersionResponse{
			VersionID:    d.Latest.ID,
			Status:       string(d.Latest.Status),
			RejectReason: optional(d.Latest.RejectReason),
			SourceType:   string(d.Latest.SourceType),
			CreatedAt:    clock.Format(d.Latest.CreatedAt),
		},
	}
}

func toVersionResponse(v preset.Version) versionResponse {
	return versionResponse{
		VersionID:    v.ID,
		PresetID:     v.PresetID,
		SourceType:   string(v.SourceType),
		RepoURL:      optional(v.RepoURL),
		RepoRef:      optional(v.RepoRef),
		FileSize:     v.FileSize,
		SHA256:       v.SHA256,
		Status:       string(v.Status),
		RejectReason: optional(v.RejectReason),
		CreatedAt:    clock.Format(v.CreatedAt),
	}
}

func toPresetListResponse(items []preset.Preset, next *preset.Cursor) presetListResponse {
	out := presetListResponse{Presets: make([]presetResponse, 0, len(items)), NextCursor: encodeCursor(next)}
	for _, p := range items {
		out.Presets = append(out.Presets, toPresetResponse(p))
	}
	return out
}

func toMyPresetListResponse(items []preset.Detail, next *preset.Cursor) myPresetListResponse {
	out := myPresetListResponse{Presets: make([]myPresetResponse, 0, len(items)), NextCursor: encodeCursor(next)}
	for _, d := range items {
		out.Presets = append(out.Presets, toMyPresetResponse(d))
	}
	return out
}

func toVersionListResponse(items []preset.Version, next *preset.Cursor) versionListResponse {
	out := versionListResponse{Versions: make([]versionResponse, 0, len(items)), NextCursor: encodeCursor(next)}
	for _, v := range items {
		out.Versions = append(out.Versions, toVersionResponse(v))
	}
	return out
}

func toPurchaseResponse(p purchase.Purchase) purchaseResponse {
	return purchaseResponse{
		PurchaseID:          p.ID,
		PresetID:            p.PresetID,
		AmountKrw:           p.AmountKrw,
		Status:              string(p.Status),
		PaddleTransactionID: optional(p.TransactionID),
		CreatedAt:           clock.Format(p.CreatedAt),
	}
}

func toPurchaseListResponse(items []purchase.Purchase, next *preset.Cursor) purchaseListResponse {
	out := purchaseListResponse{Purchases: make([]purchaseResponse, 0, len(items)), NextCursor: encodeCursor(next)}
	for _, p := range items {
		out.Purchases = append(out.Purchases, toPurchaseResponse(p))
	}
	return out
}

func toSurveyResponse(s *survey.Survey) surveyResponse {
	out := surveyResponse{Version: s.Version, ToolQuestionID: s.ToolQuestionID, Questions: make([]questionResponse, 0, len(s.Questions))}
	for _, q := range s.Questions {
		qr := questionResponse{ID: q.ID, Category: q.Category, Text: q.Text, Type: q.Type, Required: q.Required, Options: make([]optionResponse, 0, len(q.Options))}
		if q.ShowIf != nil {
			qr.ShowIf = &showIfResponse{QuestionID: q.ShowIf.QuestionID, AnyOf: append([]string{}, q.ShowIf.AnyOf...)}
		}
		for _, o := range q.Options {
			qr.Options = append(qr.Options, optionResponse{ID: o.ID, Label: o.Label})
		}
		out.Questions = append(out.Questions, qr)
	}
	return out
}

func toCompositionResponse(c survey.Composition) compositionResponse {
	out := compositionResponse{
		Tool:            c.Tool,
		SurveyVersion:   c.SurveyVersion,
		Fragments:       make([]fragmentResponse, 0, len(c.Fragments)),
		AppliedRules:    make([]ruleResponse, 0, len(c.AppliedRules)),
		Warnings:        append([]string{}, c.Warnings...),
		Plugins:         make([]pluginResponse, 0, len(c.Plugins)),
		InstallCommands: append([]string{}, c.InstallCommands...),
	}
	for _, p := range c.Plugins {
		out.Plugins = append(out.Plugins, pluginResponse{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description, Matched: append([]string{}, p.Matched...), RequiredBy: p.RequiredBy})
	}
	for _, f := range c.Fragments {
		fr := fragmentResponse{ID: f.ID, Category: f.Category, Name: f.Name, Description: f.Description, Mode: f.Mode, Reasons: make([]reasonResponse, 0, len(f.Reasons))}
		for _, r := range f.Reasons {
			fr.Reasons = append(fr.Reasons, reasonResponse(r))
		}
		out.Fragments = append(out.Fragments, fr)
	}
	for _, r := range c.AppliedRules {
		out.AppliedRules = append(out.AppliedRules, ruleResponse(r))
	}
	return out
}

func toKitResponse(k kit.Kit) kitResponse {
	return kitResponse{
		KitID:               k.ID,
		Name:                k.Name,
		Version:             k.Version,
		CreatedAt:           clock.Format(k.CreatedAt),
		UpdatedAt:           clock.Format(k.UpdatedAt),
		compositionResponse: toCompositionResponse(k.Composition),
	}
}

func toKitListResponse(items []kit.Summary) kitListResponse {
	out := kitListResponse{Kits: make([]kitSummaryResponse, 0, len(items))}
	for _, s := range items {
		out.Kits = append(out.Kits, kitSummaryResponse{
			KitID:         s.ID,
			Name:          s.Name,
			Tool:          s.Tool,
			Version:       s.Version,
			FragmentCount: s.FragmentCount,
			CreatedAt:     clock.Format(s.CreatedAt),
			UpdatedAt:     clock.Format(s.UpdatedAt),
		})
	}
	return out
}

func toRemoteResponse(m usecase.Manifest) remoteResponse {
	out := remoteResponse{
		KitID:           m.Kit.ID,
		Name:            m.Kit.Name,
		Tool:            m.Kit.Composition.Tool,
		Version:         m.Kit.Version,
		SurveyVersion:   m.Kit.Composition.SurveyVersion,
		UpdatedAt:       clock.Format(m.Kit.UpdatedAt),
		Fragments:       make([]remoteFragmentResponse, 0, len(m.Fragments)),
		Warnings:        append([]string{}, m.Warnings...),
		Plugins:         make([]remotePluginResponse, 0, len(m.Plugins)),
		InstallCommands: append([]string{}, m.InstallCommands...),
	}
	for _, p := range m.Plugins {
		out.Plugins = append(out.Plugins, remotePluginResponse{ID: p.ID, Marketplace: p.Marketplace, Title: p.Title, Description: p.Description})
	}
	for _, f := range m.Fragments {
		out.Fragments = append(out.Fragments, remoteFragmentResponse{
			ID: f.ID, Category: f.Category, Name: f.Name, Description: f.Description, Mode: f.Mode, Instruction: f.Instruction,
		})
	}
	return out
}

func toPlansResponse(plans []subscription.Plan) plansResponse {
	out := plansResponse{Plans: make([]planResponse, 0, len(plans))}
	for _, p := range plans {
		pr := planResponse{Code: p.Code, Name: p.Name, Products: append([]string{}, p.Products...), Prices: make([]priceResponse, 0, len(p.Prices))}
		for _, price := range p.Prices {
			pr.Prices = append(pr.Prices, priceResponse{Interval: string(price.Interval), PaddlePriceID: price.PaddlePriceID})
		}
		out.Plans = append(out.Plans, pr)
	}
	return out
}

func toSubscriptionEnvelope(s *subscription.Subscription) subscriptionEnvelope {
	if s == nil {
		return subscriptionEnvelope{}
	}
	out := &subscriptionResponse{Status: string(s.Status), PlanCode: s.PlanCode, Interval: string(s.Interval)}
	if s.CurrentPeriodEnd != nil {
		end := clock.Format(*s.CurrentPeriodEnd)
		out.CurrentPeriodEnd = &end
	}
	if c := s.ScheduledChange; c != nil {
		out.ScheduledChange = &scheduledChangeResponse{Action: c.Action, EffectiveAt: clock.Format(c.EffectiveAt)}
	}
	return subscriptionEnvelope{Subscription: out}
}
