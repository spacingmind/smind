package wsapi

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

// validatorFamily uses the model before the harness: OpenCode and
// Antigravity can each run models from several families.
func validatorFamily(provider, model string) string {
	m := strings.ToLower(model)
	switch {
	case strings.HasPrefix(m, "opencode-go/"):
		return "opencode-go/free"
	case strings.Contains(m, "claude"):
		return "anthropic"
	case strings.Contains(m, "gpt"), strings.HasPrefix(m, "openai/"), strings.HasPrefix(m, "o1"), strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return "openai"
	case strings.Contains(m, "gemini"):
		return "google"
	case strings.Contains(m, "grok"):
		return "xai"
	}
	switch provider {
	case "claude-native", "claude":
		return "anthropic"
	case "codex-native", "codex":
		return "openai"
	case "gemini":
		return "google"
	case "grok":
		return "xai"
	}
	return "other"
}

func trainingValidator(p store.AgentProfile) bool {
	m, n := strings.ToLower(p.Model), strings.ToLower(p.Notes)
	// Treat the OpenCode Go namespace conservatively. Explicit notes also
	// protect custom providers/models without relying on a profile's name.
	return strings.HasPrefix(m, "opencode-go/") || strings.Contains(m, ":free") ||
		strings.Contains(n, "trains on") || strings.Contains(n, "train on") ||
		strings.Contains(n, "training-on-data") || strings.Contains(n, "training on")
}

func (s *validationSeat) validatorProfile(lead store.Task, explicit string) (store.AgentProfile, error) {
	var cfg config.ValidationConfig
	var err error
	if s.profileConfig != nil {
		cfg, err = s.profileConfig()
	} else {
		var c config.Config
		c, err = config.Load()
		cfg = c.Validation
	}
	if err != nil {
		return store.AgentProfile{}, fmt.Errorf("load validation profiles: %w", err)
	}
	ps, err := s.profReg.List()
	if err != nil {
		return store.AgentProfile{}, err
	}
	byName := make(map[string]store.AgentProfile, len(ps))
	for _, p := range ps {
		byName[p.Name] = p
	}
	names := cfg.Profiles
	if len(names) == 0 {
		names = []string{validatorProfileName}
	}
	if explicit != "" {
		names = []string{explicit}
	}
	cooldowns := s.reg.ProviderCooldowns()
	eligible := []store.AgentProfile{}
	for _, name := range names {
		if name != validatorProfileName && !(strings.HasPrefix(name, "validator-") && len(name) > len("validator-")) {
			return store.AgentProfile{}, fmt.Errorf("profile %q is not a validator seat", name)
		}
		p, ok := byName[name]
		if !ok {
			return store.AgentProfile{}, fmt.Errorf("no %q profile: run `smind profile seed roles` or correct validation.profiles", name)
		}
		if trainingValidator(p) && !slices.Contains(cfg.FreeValidatorWorkspaces, lead.WorkspaceID) {
			if explicit != "" {
				return store.AgentProfile{}, fmt.Errorf("free validator %q is not allowed for workspace %d (validation.freeValidatorWorkspaces)", name, lead.WorkspaceID)
			}
			continue
		}
		if until := cooldowns[p.Provider]; until.After(time.Now()) {
			if explicit != "" {
				return store.AgentProfile{}, fmt.Errorf("validator %q is rate-limited until %s", name, until.Format(time.RFC3339))
			}
			continue
		}
		eligible = append(eligible, p)
	}
	if len(eligible) == 0 {
		return store.AgentProfile{}, fmt.Errorf("no eligible validator profiles (rate limit or free workspace allowlist)")
	}
	if explicit != "" {
		return eligible[0], nil
	}
	rows, err := s.db.ListRunsByTask(lead.ID, 1)
	if err != nil {
		return store.AgentProfile{}, err
	}
	if len(rows) > 0 {
		family := validatorFamily(rows[0].Provider, rows[0].Model)
		for _, p := range eligible {
			if validatorFamily(p.Provider, p.Model) != family {
				return p, nil
			}
		}
	}
	return eligible[0], nil
}
