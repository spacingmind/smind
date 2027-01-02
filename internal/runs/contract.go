package runs

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/skills"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
)

var (
	bundleOnce   sync.Once
	bundleCached []skills.Skill
	bundleErr    error
)

// cachedBundle reads the embedded skill bundle once per process.
func cachedBundle() ([]skills.Skill, error) {
	bundleOnce.Do(func() { bundleCached, bundleErr = skills.Bundle() })
	return bundleCached, bundleErr
}

// buildInstructions renders a profile's role text (ADR-0041 S2a): its
// Instructions, then each bundled skill named in Skills (in order) under a
// "## Skill: <name>" header with its SKILL.md frontmatter removed. An
// unknown skill name is skipped with one log line (profile validation
// already rejects unknown names; only a binary downgrade can lose one). An
// empty result means no contract. The text itself is never logged.
func buildInstructions(p store.AgentProfile) (string, error) {
	bundle, err := cachedBundle()
	if err != nil {
		return "", err
	}
	return buildInstructionsFrom(p, bundle), nil
}

func buildInstructionsFrom(p store.AgentProfile, bundle []skills.Skill) string {
	return buildInstructionsWith(p, bundle, nil)
}

// buildInstructionsWith is buildInstructionsFrom plus plugin skills: a
// "<plugin>:<skill>" name is resolved through plug against the plugins that
// are active NOW, so a skill of a disabled, removed or switched-off plugin is
// skipped (the profile still loads) and never reaches the agent.
func buildInstructionsWith(p store.AgentProfile, bundle []skills.Skill, plug func(string) (string, bool)) string {
	var b strings.Builder
	b.WriteString(p.Instructions)
	for _, name := range p.Skills {
		var body []byte
		found := false
		if strings.Contains(name, ":") {
			var text string
			if plug != nil {
				text, found = plug(name)
			}
			body = []byte(text)
		} else {
			for _, s := range bundle {
				if s.Name == name {
					body, found = s.Files["SKILL.md"], true
					break
				}
			}
		}
		if !found {
			slog.Warn("runs: profile names a skill missing from this binary; skipped", "profile", p.ID, "skill", name)
			continue
		}
		b.WriteString("\n\n## Skill: " + name + "\n\n")
		b.WriteString(strings.TrimSpace(stripFrontmatter(string(body))))
	}
	return strings.TrimSpace(b.String())
}

// stripFrontmatter removes a leading "---" ... "---" YAML block.
func stripFrontmatter(s string) string {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\xef\xbb\xbf"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return s
	}
	for {
		line, after, more := strings.Cut(rest, "\n")
		if strings.TrimRight(line, " \t") == "---" {
			return after
		}
		if !more {
			return s // unterminated block: not frontmatter
		}
		rest = after
	}
}

// withRunContract attaches the run's seat contract to ctx: the role text of
// the agent profile the run was launched with, plus the profile's per-run
// limits (ADR-0027 R5, #1068). System runs (purpose set), runs without a
// profile, a missing profile and an empty text add nothing. Nothing about
// the text is logged.
func (reg *Registry) withRunContract(ctx context.Context, r *run) context.Context {
	if r.purpose != "" {
		return ctx
	}
	extraEnv, validator := reg.runEnv(r.taskID)
	if r.profileID == 0 {
		if validator || !reg.agentToolsOn() {
			return ctx
		}
		return taskrunner.WithRunContract(ctx, taskrunner.RunContract{Mcp: reg.agentToolsPolicy(r)})
	}
	p, err := reg.st.GetAgentProfile(r.profileID)
	if err != nil {
		slog.Warn("runs: run contract skipped", "run", r.id, "profile", r.profileID, "err", err)
		return ctx
	}
	bundle, err := cachedBundle()
	if err != nil {
		slog.Warn("runs: run contract skipped", "run", r.id, "profile", r.profileID, "err", err)
		return ctx
	}
	var plug func(string) (string, bool)
	if src := reg.pluginSkillSource(); src != nil {
		plug = src.PluginSkillBody
	}
	text := buildInstructionsWith(p, bundle, plug)
	// A profile with questions: disabled (ADR-0055) takes the agent's
	// ask-the-human tool away, so it knows it cannot ask (claude only; the
	// other providers do not advertise the capability).
	var disallow []string
	if p.Questions == QuestionsDisabled {
		disallow = append(disallow, "AskUserQuestion")
	}
	c := taskrunner.RunContract{Instructions: text, DisallowedTools: disallow}
	c.MaxTurns, c.MaxBudgetUSD = profileRunLimits(p)
	if !validator && p.Name != goal.ChiefOfStaffSeat && !isDraftSeat(p) && text == "" && p.OrchestrationTools == nil && !reg.agentToolsOn() && len(disallow) == 0 && c.MaxTurns == 0 && c.MaxBudgetUSD == 0 && len(p.Tools) == 0 && (p.CodeMode == nil || !*p.CodeMode) {
		return ctx
	}
	if validator {
		// ADR-0045: a validator run gets the built-in smind entry whatever
		// its profile says; the entry's env switches `smind mcp serve` to
		// the validator-only catalogue and carries the one-time token.
		c.Mcp = &taskrunner.McpPolicy{Orchestration: true, Env: reg.mcpBaseEnv(r)}
		for k, v := range extraEnv {
			c.Mcp.Env[k] = v
		}
		return taskrunner.WithRunContract(ctx, c)
	}
	if p.Name == goal.ChiefOfStaffSeat {
		// #1589: the Chief of Staff seat gets the built-in entry with its own
		// fixed catalogue (goal reads and proposals), whatever its profile's
		// orchestration and tool settings say.
		c.Mcp = &taskrunner.McpPolicy{Orchestration: true, Env: reg.mcpBaseEnv(r)}
		c.Mcp.Env[goal.EnvSeat] = goal.ChiefOfStaffSeat
		return taskrunner.WithRunContract(ctx, c)
	}
	if seat, ok := goal.DraftSeatFor(p.Name, p.Owner); ok {
		// #1585, #1586: a draft seat (Support, Growth) gets the built-in entry
		// with its own fixed catalogue (goal reads and drafts), whatever its
		// profile says.
		c.Mcp = &taskrunner.McpPolicy{Orchestration: true, Env: reg.mcpBaseEnv(r)}
		c.Mcp.Env[goal.EnvSeat] = seat.Env
		return taskrunner.WithRunContract(ctx, c)
	}
	// #1283: the profile's MCP tool allowlist narrows what a profile run sees.
	// Validator and daemon-owned seat runs returned above keep their fixed
	// catalogue: the allowlist cannot widen, and those seats are not user-narrowed.
	c.Tools = append([]string(nil), p.Tools...)
	if p.OrchestrationTools != nil {
		// Hiding the tools from a seat is a seat rule: while those are off, a
		// profile is a preset and every agent has the tools.
		tools := *p.OrchestrationTools || !reg.ToolOn(toolsets.SeatRules)
		c.Mcp = &taskrunner.McpPolicy{Orchestration: tools}
		if tools {
			c.Mcp.Env = reg.mcpBaseEnv(r)
		}
		// #1296: a managed seat (a lead or a peer) gets the read-only fast
		// tools unless its profile switches them off. Validators, daemon
		// seats and the fixed-catalogue seats above keep their catalogue.
		if p.FastTools == nil || *p.FastTools {
			c.Mcp.FastTools = true
			c.Mcp.FastEnv = map[string]string{"SMIND_HOME": reg.smindHomeDir(), "SMIND_RUN_ID": r.id}
		}
	} else if reg.agentToolsOn() {
		c.Mcp = reg.agentToolsPolicy(r)
	}
	// #1695: opt-in Code Mode (smind-code) attaches across Claude Agent SDK,
	// Codex, OpenCode, and ACP while keeping CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0
	// pinned.
	if p.CodeMode != nil && *p.CodeMode {
		if c.Mcp == nil {
			c.Mcp = &taskrunner.McpPolicy{Additive: true}
		}
		c.Mcp.CodeMode = true
		c.Mcp.CodeEnv = map[string]string{"SMIND_HOME": reg.smindHomeDir(), "SMIND_RUN_ID": r.id}
	}
	return taskrunner.WithRunContract(ctx, c)
}

// SetAgentTools says whether a run with no seat contract gets smind's agent
// tools next to the person's own MCP servers (orchestration.agentTools).
func (reg *Registry) SetAgentTools(on bool) { reg.agentTools.Store(on) }

func (reg *Registry) agentToolsOn() bool { return reg.agentTools.Load() }

func (reg *Registry) agentToolsPolicy(r *run) *taskrunner.McpPolicy {
	return &taskrunner.McpPolicy{Additive: true, Orchestration: true, Env: reg.mcpBaseEnv(r)}
}

// mcpBaseEnv is the built-in MCP entry's base env: run identity plus the
// daemon home. Shared by the branches of withRunContract that force the
// built-in entry on (validator, seat, orchestration profile).
func (reg *Registry) mcpBaseEnv(r *run) map[string]string {
	return map[string]string{
		"SMIND_HOME":    reg.smindHomeDir(),
		"SMIND_RUN_ID":  r.id,
		"SMIND_TASK_ID": strconv.FormatInt(r.taskID, 10),
		"SMIND_CHAT_ID": strconv.FormatInt(r.chatID, 10),
	}
}

// profileRunLimits reads the ADR-0027 R5 per-run limits off a profile
// (#1068) in the shapes the run and its contract carry: 0 = unset. The
// budget has no default: unset stays unset (no cap, nothing invented).
func profileRunLimits(p store.AgentProfile) (maxTurns int, budgetUSD float64) {
	if p.MaxTurns != nil && *p.MaxTurns > 0 {
		maxTurns = int(*p.MaxTurns)
	}
	if p.BudgetUSD != nil && *p.BudgetUSD > 0 {
		budgetUSD = *p.BudgetUSD
	}
	return maxTurns, budgetUSD
}

// profileHasContract reports whether a profile makes a run a contract run
// for the disposition rules (#1068): a seat contract (orchestration tools
// set) or any of the per-run limits. A profile with none of these is
// legacy and its runs keep today's dispositions exactly.
func profileHasContract(p store.AgentProfile) bool {
	return p.OrchestrationTools != nil || p.MaxTurns != nil || p.BudgetUSD != nil || p.MaxConcurrentRuns != nil
}

// SetRunEnvSource installs the hook that supplies extra MCP environment for a
// task's runs (the validator seat, ADR-0045). The returned map is policy, never
// logged.
func (reg *Registry) SetRunEnvSource(fn func(taskID int64) (map[string]string, bool)) {
	reg.mu.Lock()
	reg.runEnvSource = fn
	reg.mu.Unlock()
}

func (reg *Registry) runEnv(taskID int64) (map[string]string, bool) {
	reg.mu.Lock()
	fn := reg.runEnvSource
	reg.mu.Unlock()
	if fn == nil {
		return nil, false
	}
	return fn(taskID)
}

// SetSmindHome records the daemon's home directory, handed to orchestration
// seats' built-in MCP server as SMIND_HOME (ADR-0041 S2b).
func (reg *Registry) SetSmindHome(dir string) {
	reg.mu.Lock()
	reg.smindHome = dir
	reg.mu.Unlock()
}

func (reg *Registry) smindHomeDir() string {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.smindHome
}

// isDraftSeat reports whether p is a pack's own draft seat (#1585, #1586).
func isDraftSeat(p store.AgentProfile) bool {
	_, ok := goal.DraftSeatFor(p.Name, p.Owner)
	return ok
}
