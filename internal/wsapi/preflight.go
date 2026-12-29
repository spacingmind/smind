package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/spacingmind/smind/internal/treechannel"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
)

// Preflight check statuses.
const (
	preflightOK      = "ok"
	preflightWarn    = "warn"
	preflightFail    = "fail"
	preflightUnknown = "unknown"
)

// Preflight machine-readable reason codes.
const (
	reasonAuthExpired          = "auth_expired"
	reasonMissingSecret        = "missing_secret"
	reasonInvalidThinking      = "invalid_thinking_level"
	reasonInvalidModel         = "invalid_model"
	reasonModelNotInPlan       = "model_not_in_plan"
	reasonChatProviderMismatch = "chat_provider_mismatch"
	reasonProfileNotChild      = "profile_not_child"
	reasonSeatNotInPolicy      = "seat_not_in_policy"
	reasonPlanWindowExhausted  = "plan_window_exhausted"
)

// preflightDeps bundles the read-only daemon state seat preflight inspects.
// Every field is optional so minimal test harnesses degrade cleanly.
type preflightDeps struct {
	runner       *taskrunner.Runner
	acctReg      *accounts.Registry
	reg          *runs.Registry
	profReg      *profiles.Registry
	db           *store.Store
	gate         *gateSource
	policyEngine *permpolicy.Engine
	// treeLim rate-limits the tree posts this daemon writes on a seat's behalf
	// (the route-held question, #1280); nil = unlimited.
	treeLim *treechannel.Limiter
}

// preflightInput is one dispatch or profile.check evaluation request.
type preflightInput struct {
	RC             *requestContext
	TaskID         int64
	ChatID         int64
	Profile        *store.AgentProfile
	Provider       string
	Model          string
	ThinkingLevel  taskrunner.ThinkingLevel
	SwitchProvider bool
	IncludeChat    bool
	Now            time.Time
}

// preflightCheck is one check's structured outcome.
type preflightCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

// preflightResult is the aggregated outcome returned by profile.check and
// enforced by task.create and run.start (#1423).
type preflightResult struct {
	OK        bool             `json:"ok"`
	ProfileID int64            `json:"profileId,omitempty"`
	Profile   string           `json:"profile,omitempty"`
	Provider  string           `json:"provider,omitempty"`
	Checks    []preflightCheck `json:"checks"`
	Warnings  []string         `json:"warnings,omitempty"`
}

// FirstError returns an error describing the first failing check, or nil when
// every check passed (warnings and unknown checks do not fail).
func (r preflightResult) FirstError() error {
	for _, c := range r.Checks {
		if c.Status != preflightFail {
			continue
		}
		msg := c.Message
		if c.Reason != "" {
			msg = c.Reason + ": " + msg
		}
		if c.Hint != "" {
			msg += " (fix: " + c.Hint + ")"
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// runPreflight runs all applicable seat preflight checks without side effects
// and without reading any external CLI credential or token files.
func runPreflight(deps *preflightDeps, in preflightInput) preflightResult {
	res := preflightResult{OK: true}
	if deps == nil {
		return res
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	provider := in.Provider
	model := in.Model
	thinking := in.ThinkingLevel
	if in.Profile != nil {
		res.ProfileID = in.Profile.ID
		res.Profile = in.Profile.Name
		if provider == "" {
			provider = in.Profile.Provider
		}
		if model == "" {
			model = in.Profile.Model
		}
		if thinking == "" {
			thinking = taskrunner.ThinkingLevel(in.Profile.ThinkingLevel)
		}
	}
	res.Provider = provider

	add := func(c preflightCheck) {
		res.Checks = append(res.Checks, c)
		switch c.Status {
		case preflightFail:
			res.OK = false
		case preflightWarn:
			w := c.Message
			if c.Hint != "" {
				w += " (" + c.Hint + ")"
			}
			res.Warnings = append(res.Warnings, w)
		}
	}

	// 1. Caller child-profile check (AC3).
	if c, ok := preflightCheckChildProfile(deps, in.RC, in.Profile); ok {
		add(c)
	}

	// 2. Chat provider match check.
	if in.IncludeChat && !in.SwitchProvider && in.TaskID > 0 && deps.db != nil {
		if c, ok := preflightCheckChatProvider(deps.db, in.TaskID, in.ChatID, provider); ok {
			add(c)
		}
	}

	// 3. Provider login / credential check (AC1).
	if provider != "" {
		add(preflightCheckLogin(deps, provider, now))
	}

	// 4. Model check (AC2).
	if provider != "" {
		if c, ok := preflightCheckModel(deps, provider, model, now); ok {
			add(c)
		}
	}

	// 5. Thinking level check (AC2).
	if provider != "" {
		add(preflightCheckThinking(deps, provider, model, thinking, in.Profile != nil))
	}

	// 6. Permission policy seat check (AC4 — warns only, never refuses).
	if in.Profile != nil && deps.policyEngine != nil {
		if c, ok := preflightCheckPolicySeat(deps.policyEngine, *in.Profile); ok {
			add(c)
		}
	}

	// 7. Plan window exhausted check (warns with reset time when known).
	if provider != "" {
		add(preflightCheckPlanWindow(deps, provider, model, now))
	}

	return res
}

func preflightCheckChildProfile(deps *preflightDeps, rc *requestContext, target *store.AgentProfile) (preflightCheck, bool) {
	if rc == nil || !rc.runScoped || rc.sendGrantID != 0 || target == nil {
		return preflightCheck{}, false
	}
	var getProfile func(int64) (store.AgentProfile, error)
	if deps.profReg != nil {
		getProfile = deps.profReg.Get
	} else if deps.db != nil {
		getProfile = deps.db.GetAgentProfile
	}
	seat, ok := dispatchCallerSeat(rc, deps.reg, getProfile)
	if !ok || !managed(seat) || !deps.reg.ToolOn(toolsets.SeatRules) {
		return preflightCheck{}, false
	}
	if seat.ChildPolicy == "none" {
		return preflightCheck{
			Name:    "child_profile",
			Status:  preflightFail,
			Reason:  reasonProfileNotChild,
			Message: "your seat may not launch or message other agents (childPolicy none)",
			Hint:    fmt.Sprintf("ask a human to update seat %q childPolicy", seat.Name),
		}, true
	}
	if !mayLaunch(seat, *target) {
		msg := fmt.Sprintf("profile %d (%s) is not one of your child profiles", target.ID, target.Name)
		if seat.ChildPolicy == "profiles" {
			msg = fmt.Sprintf("profile %d (%s) is not one of your child profiles (allowed: %s)", target.ID, target.Name, joinIDs(seat.ChildProfileIDs))
		} else if seat.ChildPolicy == "leaf" {
			msg = fmt.Sprintf("profile %d (%s) is not one of your child profiles (childPolicy leaf allows only profiles without orchestration tools)", target.ID, target.Name)
		}
		return preflightCheck{
			Name:    "child_profile",
			Status:  preflightFail,
			Reason:  reasonProfileNotChild,
			Message: msg,
			Hint:    fmt.Sprintf("add profile %d to %q child_profile_ids or pick an allowed child profile", target.ID, seat.Name),
		}, true
	}
	return preflightCheck{
		Name:    "child_profile",
		Status:  preflightOK,
		Message: fmt.Sprintf("profile %d (%s) is allowed by seat %q", target.ID, target.Name, seat.Name),
	}, true
}

func preflightCheckChatProvider(db *store.Store, taskID, chatID int64, provider string) (preflightCheck, bool) {
	var (
		chat store.Chat
		err  error
	)
	if chatID > 0 {
		chat, err = db.GetChat(chatID)
		if err != nil || chat.TaskID != taskID {
			return preflightCheck{}, false
		}
	} else {
		chats, listErr := db.ListChatsByTask(taskID, true)
		if listErr != nil || len(chats) == 0 {
			return preflightCheck{}, false
		}
		chat = chats[0]
	}
	if chat.Provider == nil || *chat.Provider == "" || provider == "" {
		return preflightCheck{}, false
	}
	if *chat.Provider != provider {
		return preflightCheck{
			Name:    "chat_provider",
			Status:  preflightFail,
			Reason:  reasonChatProviderMismatch,
			Message: fmt.Sprintf("chat %d is bound to provider %q, got %q", chat.ID, *chat.Provider, provider),
			Hint:    fmt.Sprintf("start a new chat for this provider (smind task chat new %d, then --chat <id>)", taskID),
		}, true
	}
	return preflightCheck{
		Name:    "chat_provider",
		Status:  preflightOK,
		Message: fmt.Sprintf("chat %d matches provider %q", chat.ID, provider),
	}, true
}

func preflightCheckLogin(deps *preflightDeps, provider string, now time.Time) preflightCheck {
	var (
		spec    providers.Spec
		hasSpec bool
	)
	if deps.runner != nil {
		spec, hasSpec = deps.runner.Providers().Get(provider)
	}
	hint := providerLoginHint(spec, provider)

	// 1. Required provider secrets (custom / instance / plugin providers).
	if deps.runner != nil {
		var unset []string
		for _, s := range providerSecretViews(deps.runner, provider) {
			if s.Required && !s.Set {
				unset = append(unset, s.Name)
			}
		}
		if len(unset) > 0 {
			return preflightCheck{
				Name:    "login",
				Status:  preflightFail,
				Reason:  reasonMissingSecret,
				Message: fmt.Sprintf("provider %q is missing required secret(s): %s", provider, strings.Join(unset, ", ")),
				Hint:    fmt.Sprintf("set the secret in Settings -> Providers or run `smind provider set-secret %s <name>`", provider),
			}
		}
	}

	// 2. Recent auth_expired failure tracked by the daemon's gate source.
	if deps.gate != nil && deps.gate.isRecentAuthExpired(provider, now) {
		return preflightCheck{
			Name:    "login",
			Status:  preflightFail,
			Reason:  reasonAuthExpired,
			Message: fmt.Sprintf("provider %q login is expired or missing", provider),
			Hint:    hint,
		}
	}

	// 3. Stored smind account credentials (API keys; never reads external CLI token files).
	if deps.acctReg != nil && hasSpec && spec.AccountProvider != "" {
		res := testProviderCredential(deps.acctReg, spec.AccountProvider)
		if res.OK {
			return preflightCheck{
				Name:    "login",
				Status:  preflightOK,
				Message: fmt.Sprintf("provider %q: %s", provider, res.Detail),
			}
		}
		if strings.Contains(res.Detail, "expired") {
			return preflightCheck{
				Name:    "login",
				Status:  preflightFail,
				Reason:  reasonAuthExpired,
				Message: fmt.Sprintf("provider %q: %s", provider, res.Detail),
				Hint:    hint,
			}
		}
	}

	// No reliable signal (e.g. CLI-managed OAuth login with no recent auth failure):
	// report unknown and never refuse.
	return preflightCheck{
		Name:    "login",
		Status:  preflightUnknown,
		Message: fmt.Sprintf("provider %q login status is unknown (managed outside smind; no recent auth failure recorded)", provider),
	}
}

func providerLoginHint(spec providers.Spec, provider string) string {
	if spec.Health.Login != "" {
		return spec.Health.Login
	}
	base := spec.Base()
	if base == "" {
		base = provider
	}
	switch base {
	case providers.IDClaudeNative:
		return "run `claude auth login` (or `/login` in Claude Code)"
	case providers.IDCodexNative:
		return "run `codex login`"
	case providers.IDOpenCode:
		return "run `opencode auth login`"
	case providers.IDKimi:
		return "run `smind account add kimi <label>` or add the API key in Settings -> Providers"
	default:
		if spec.CredentialKind == "api-key" && spec.AccountProvider != "" {
			return fmt.Sprintf("run `smind account add %s <label>` or add the API key in Settings -> Providers", spec.AccountProvider)
		}
		return fmt.Sprintf("sign in to %s (see Settings -> Providers)", provider)
	}
}

func preflightCheckModel(deps *preflightDeps, provider, model string, now time.Time) (preflightCheck, bool) {
	if deps.runner == nil {
		return preflightCheck{}, false
	}
	catalog, ok := deps.runner.ProviderCatalogFor(taskrunner.Provider(provider))
	if !ok {
		return preflightCheck{}, false
	}
	if model == "" {
		return preflightCheck{
			Name:    "model",
			Status:  preflightOK,
			Message: fmt.Sprintf("provider %q using default model", provider),
		}, true
	}
	if err := taskrunner.ValidateModel(catalog, model); err != nil {
		hint := "omit model to use the provider default"
		if catalog.ModelsDiscovered && len(catalog.Models) > 0 {
			ids := make([]string, len(catalog.Models))
			for i, m := range catalog.Models {
				ids[i] = m.ID
			}
			hint = "valid models: " + strings.Join(ids, ", ")
		}
		return preflightCheck{
			Name:    "model",
			Status:  preflightFail,
			Reason:  reasonInvalidModel,
			Message: err.Error(),
			Hint:    hint,
		}, true
	}
	if deps.gate != nil && deps.gate.isRecentModelNotInPlan(provider, model, now) {
		return preflightCheck{
			Name:    "model",
			Status:  preflightFail,
			Reason:  reasonModelNotInPlan,
			Message: fmt.Sprintf("model %q is not in provider %q's plan", model, provider),
			Hint:    "pick another model supported by this plan",
		}, true
	}
	return preflightCheck{
		Name:    "model",
		Status:  preflightOK,
		Message: fmt.Sprintf("model %q is valid for provider %q", model, provider),
	}, true
}

func preflightCheckThinking(deps *preflightDeps, provider, model string, thinking taskrunner.ThinkingLevel, hasProfile bool) preflightCheck {
	if thinking == "" {
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightOK,
			Message: "using provider default thinking level",
		}
	}
	if !thinking.IsValid() {
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightFail,
			Reason:  reasonInvalidThinking,
			Message: fmt.Sprintf("invalid thinking level %q", thinking),
			Hint:    "use a lowercase level supported by the provider, or omit thinkingLevel",
		}
	}
	if deps.runner == nil {
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightUnknown,
			Message: fmt.Sprintf("thinking level %q not verified (runner unavailable)", thinking),
		}
	}
	catalog, ok := deps.runner.ProviderCatalogFor(taskrunner.Provider(provider))
	if !ok {
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightUnknown,
			Message: fmt.Sprintf("thinking level %q not verified (unknown provider %q)", thinking, provider),
		}
	}
	kind := deps.runner.RunnerKind(taskrunner.Provider(provider))
	_, note, err := taskrunner.ResolveLevel(catalog, kind, model, thinking, true)
	if err != nil {
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightFail,
			Reason:  reasonInvalidThinking,
			Message: err.Error(),
			Hint:    "choose a supported thinking level listed above, or omit thinkingLevel",
		}
	}
	if note != "" {
		// ACP with per-model thinking options before discovery: unknown, do not refuse.
		if kind == providers.RunnerACP && catalog.PerModelThinkingOptions && !catalog.ModelsDiscovered {
			return preflightCheck{
				Name:    "thinking",
				Status:  preflightUnknown,
				Message: fmt.Sprintf("thinking level %q for %s not yet verified (models not discovered)", thinking, provider),
			}
		}
		// Providers that take no reasoning level (e.g. ACP providers without per-model thinking options):
		// refuse on profile/seat preflight; raw sends keep ResolveLevel's drop-with-note behavior.
		if !hasProfile {
			return preflightCheck{
				Name:    "thinking",
				Status:  preflightOK,
				Message: note,
			}
		}
		return preflightCheck{
			Name:    "thinking",
			Status:  preflightFail,
			Reason:  reasonInvalidThinking,
			Message: fmt.Sprintf("thinking level %q is not supported by %s (valid options: none)", thinking, provider),
			Hint:    "remove thinkingLevel from the profile or omit --thinking",
		}
	}
	return preflightCheck{
		Name:    "thinking",
		Status:  preflightOK,
		Message: fmt.Sprintf("thinking level %q is supported by %s", thinking, provider),
	}
}

func preflightCheckPolicySeat(engine *permpolicy.Engine, prof store.AgentProfile) (preflightCheck, bool) {
	role := permpolicy.SeatRole(prof.Name)
	if role != "lead" && role != "validator" {
		return preflightCheck{}, false
	}
	st := engine.Status()
	if !st.Enabled && (!st.Exists || !st.Valid) {
		return preflightCheck{}, false
	}
	rules := engine.Rules()
	if policyCoversSeat(rules, prof.Name) {
		return preflightCheck{
			Name:    "policy_seat",
			Status:  preflightOK,
			Message: fmt.Sprintf("seat %q is covered by permission policy rules", prof.Name),
		}, true
	}
	return preflightCheck{
		Name:    "policy_seat",
		Status:  preflightWarn,
		Reason:  reasonSeatNotInPolicy,
		Message: fmt.Sprintf("seat %q is absent from every permission policy rule; every command will ask a human", prof.Name),
		Hint:    fmt.Sprintf("add %q or role %q to seats: in steward/policy.yaml", prof.Name, role),
	}, true
}

// policyCoversSeat reports whether any policy rule's seats list covers name
// (exact profile name or its role via permpolicy.SeatRole). When no rule in
// the policy scopes by seats at all, any allow rule counts as covering all seats.
func policyCoversSeat(rules []permpolicy.Rule, name string) bool {
	if name == "" || len(rules) == 0 {
		return false
	}
	role := permpolicy.SeatRole(name)
	hasSeatScopedRule := false
	hasUnscopedAllow := false
	for _, r := range rules {
		if len(r.Match.Seats) == 0 {
			if r.Action == permpolicy.ActionAllow {
				hasUnscopedAllow = true
			}
			continue
		}
		hasSeatScopedRule = true
		for _, s := range r.Match.Seats {
			if s == name || (role != "" && s == role) {
				return true
			}
		}
	}
	return !hasSeatScopedRule && hasUnscopedAllow
}

func preflightCheckPlanWindow(deps *preflightDeps, provider, model string, now time.Time) preflightCheck {
	var (
		until     time.Time
		exhausted bool
	)
	if deps.reg != nil {
		if u, ok := deps.reg.ProviderWindowEnd(provider, now); ok {
			exhausted = true
			until = u
		}
		if u, ok := deps.reg.ProviderCooldownAt(provider, now); ok {
			exhausted = true
			if u.After(until) {
				until = u
			}
		}
	}
	if !exhausted && deps.gate != nil {
		if u, ok := deps.gate.planWindowExhausted(provider, model, now); ok {
			exhausted = true
			until = u
		}
	}
	if !exhausted {
		return preflightCheck{
			Name:    "plan_window",
			Status:  preflightOK,
			Message: fmt.Sprintf("provider %q plan window is available", provider),
		}
	}
	msg := fmt.Sprintf("provider %q plan window is exhausted", provider)
	if !until.IsZero() {
		msg = fmt.Sprintf("provider %q plan window is exhausted (resets %s)", provider, until.UTC().Format(time.RFC3339))
	}
	return preflightCheck{
		Name:    "plan_window",
		Status:  preflightWarn,
		Reason:  reasonPlanWindowExhausted,
		Message: msg,
		Hint:    "wait until reset or pick a profile on another provider",
	}
}

// handleProfileCheck runs the shared seat preflight checks on demand for one
// profile (`smind profile check <id>`, #1423 AC5).
func handleProfileCheck(pf *preflightDeps) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID            int64  `json:"id"`
			Model         string `json:"model"`
			ThinkingLevel string `json:"thinkingLevel"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("profile.check: invalid params: %w", err)
		}
		if p.ID <= 0 {
			return nil, fmt.Errorf("profile.check: id is required")
		}
		if pf == nil || pf.profReg == nil {
			return nil, fmt.Errorf("profile.check: profile registry unavailable")
		}
		prof, err := pf.profReg.Get(p.ID)
		if err != nil {
			return nil, fmt.Errorf("profile.check: %w", err)
		}
		model := prof.Model
		if p.Model != "" {
			model = p.Model
		}
		thinking := taskrunner.ThinkingLevel(prof.ThinkingLevel)
		if p.ThinkingLevel != "" {
			thinking = taskrunner.ThinkingLevel(p.ThinkingLevel)
		}
		return runPreflight(pf, preflightInput{
			RC:            rc,
			Profile:       &prof,
			Provider:      prof.Provider,
			Model:         model,
			ThinkingLevel: thinking,
		}), nil
	}
}
