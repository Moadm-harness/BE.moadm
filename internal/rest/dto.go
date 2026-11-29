package rest

import (
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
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
