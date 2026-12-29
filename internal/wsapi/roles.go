package wsapi

import (
	"fmt"

	"github.com/spacingmind/smind/internal/auth"
)

// methodAccess classifies the minimum role required to invoke a wsapi RPC when
// optional users and roles are enabled (Issue #1299, Discussion #1154).
// Any method not listed in methodAccessTable defaults to accessAdmin (fail closed).
type methodAccess int

const (
	// accessAdmin requires RoleAdmin (default for unlisted methods).
	accessAdmin methodAccess = iota
	// accessOperator allows RoleOperator and RoleAdmin.
	accessOperator
	// accessServiceOp allows RoleServiceAccount, RoleOperator, and RoleAdmin.
	// It covers operational automation (starting/stopping runs, workflows) but
	// never permission approvals, human questions, grants, or daemon admin.
	accessServiceOp
	// accessReadOnly allows every authenticated role (read-only, service-account,
	// operator, admin).
	accessReadOnly
)

func (a methodAccess) requiredLabel() string {
	switch a {
	case accessReadOnly:
		return string(auth.RoleReadOnly)
	case accessServiceOp:
		return "service-account or operator"
	case accessOperator:
		return string(auth.RoleOperator)
	default:
		return string(auth.RoleAdmin)
	}
}

func (a methodAccess) allows(role auth.Role) bool {
	switch role {
	case auth.RoleAdmin:
		return true
	case auth.RoleOperator:
		return a == accessReadOnly || a == accessServiceOp || a == accessOperator
	case auth.RoleServiceAccount:
		return a == accessReadOnly || a == accessServiceOp
	case auth.RoleReadOnly:
		return a == accessReadOnly
	default:
		return false
	}
}

// methodAccessTable classifies every registered wsapi RPC method.
// TestRoleTable_CoversAllHandlers enforces that every handler in New() has an
// explicit entry here; unknown methods fail closed to accessAdmin.
var methodAccessTable = map[string]methodAccess{
	// Accounts
	"account.list":             accessReadOnly,
	"account.add":              accessAdmin,
	"account.remove":           accessAdmin,
	"account.rename":           accessAdmin,
	"account.updateCredential": accessAdmin,
	"account.updateModels":     accessAdmin,

	// Appearance
	"appearance.get": accessReadOnly,
	"appearance.set": accessOperator,

	// Automations
	"automation.list":         accessReadOnly,
	"automation.get":          accessReadOnly,
	"automation.audit":        accessReadOnly,
	"automation.memory.get":   accessReadOnly,
	"automation.fire":         accessServiceOp,
	"automation.resume":       accessOperator,
	"automation.create":       accessAdmin,
	"automation.update":       accessAdmin,
	"automation.delete":       accessAdmin,
	"automation.enable":       accessAdmin,
	"automation.disable":      accessAdmin,
	"automation.memory.clear": accessAdmin,

	// Browser
	"browser.settings.get": accessReadOnly,
	"browser.session.stop": accessOperator,
	"browser.settings.set": accessAdmin,
	"browser.data.clear":   accessAdmin,

	// Chats
	"chat.list":             accessReadOnly,
	"chat.get":              accessReadOnly,
	"chat.boundaries":       accessReadOnly,
	"chat.compactions":      accessReadOnly,
	"chat.queueGet":         accessReadOnly,
	"chat.queueList":        accessReadOnly,
	"chat.sendGrant.list":   accessReadOnly,
	"chat.create":           accessServiceOp,
	"chat.rename":           accessOperator,
	"chat.rewind":           accessOperator,
	"chat.archive":          accessOperator,
	"chat.compact":          accessOperator,
	"chat.compactRestore":   accessOperator,
	"chat.fork":             accessOperator,
	"chat.forkSeed":         accessOperator,
	"chat.queueCancel":      accessOperator,
	"chat.sendGrant.create": accessOperator,
	"chat.sendGrant.revoke": accessOperator,

	// Client view
	"client.view.get": accessReadOnly,
	"client.view.set": accessOperator,
	"client.whoami":   accessReadOnly,

	// Knowledge
	"knowledge.search":  accessReadOnly,
	"knowledge.status":  accessReadOnly,
	"knowledge.rebuild": accessAdmin,

	// Config & daemon
	"config.get":           accessReadOnly,
	"tools.list":           accessReadOnly,
	"config.set":           accessAdmin,
	"config.reload":        accessAdmin,
	"daemon.info":          accessReadOnly,
	"daemon.setPassword":   accessAdmin,
	"daemon.tailscale.get": accessReadOnly,
	"daemon.tailscale.set": accessAdmin,
	"db.compact":           accessAdmin,
	"debug.memory":         accessReadOnly,
	"doctor.sessions":      accessReadOnly,

	// Events (per-connection handlers)
	"events.subscribe":   accessReadOnly,
	"events.unsubscribe": accessReadOnly,

	// Files & host FS
	"file.list":      accessReadOnly,
	"file.read":      accessReadOnly,
	"file.readRange": accessReadOnly,
	"file.stat":      accessReadOnly,
	"file.write":     accessOperator,
	"fs.listDir":     accessReadOnly,

	// Forge
	"forge.status":   accessReadOnly,
	"forge.repos":    accessReadOnly,
	"forge.search":   accessReadOnly,
	"forge.setToken": accessAdmin,
	"forge.logout":   accessAdmin,

	// Handoff
	"handoff.show":   accessReadOnly,
	"handoff.submit": accessServiceOp,
	"handoff.review": accessOperator,

	// Review labels (#1284)
	"review.labels.export": accessReadOnly,

	// Inbox
	"inbox.list":    accessReadOnly,
	"inbox.count":   accessReadOnly,
	"inbox.seen":    accessOperator,
	"inbox.snooze":  accessOperator,
	"inbox.act":     accessOperator,
	"inbox.resolve": accessOperator,

	// Learning
	"learning.status":               accessReadOnly,
	"learning.jobs.list":            accessReadOnly,
	"learning.proposals.list":       accessReadOnly,
	"learning.proposals.get":        accessReadOnly,
	"learning.proposals.prevalence": accessReadOnly,
	"learning.probe.list":           accessReadOnly,
	"learning.probe.get":            accessReadOnly,
	"learning.probe.estimate":       accessReadOnly,
	"learning.skills.list":          accessReadOnly,
	"learning.skills.get":           accessReadOnly,
	"learning.skills.export":        accessReadOnly,
	"learning.reflect":              accessOperator,
	"learning.curate":               accessOperator,
	"learning.forget":               accessOperator,
	"learning.probe.start":          accessOperator,
	"learning.probe.cancel":         accessOperator,
	"learning.proposals.approve":    accessOperator,
	"learning.proposals.reject":     accessOperator,
	"learning.skills.archive":       accessOperator,
	"learning.skills.delete":        accessOperator,
	"learning.skills.disable":       accessOperator,
	"learning.skills.enable":        accessOperator,
	"learning.skills.pin":           accessOperator,
	"learning.skills.restore":       accessOperator,
	"learning.skills.undo":          accessOperator,
	"learning.skills.unpin":         accessOperator,
	"learning.setMode":              accessAdmin,

	// Line report & stop
	"line.report":       accessReadOnly,
	"line.stop.status":  accessReadOnly,
	"line.stop.pull":    accessOperator,
	"line.stop.release": accessOperator,

	// MCP servers
	"mcp.list":       accessReadOnly,
	"mcp.get":        accessReadOnly,
	"mcp.create":     accessAdmin,
	"mcp.update":     accessAdmin,
	"mcp.delete":     accessAdmin,
	"mcp.setEnabled": accessAdmin,

	// Memory
	"memory.list":     accessReadOnly,
	"memory.get":      accessReadOnly,
	"memory.search":   accessReadOnly,
	"memory.write":    accessOperator,
	"memory.set":      accessOperator,
	"memory.activate": accessOperator,
	"memory.delete":   accessOperator,

	// Company profile (#1573)
	"company.profile.get": accessReadOnly,
	"company.profile.set": accessOperator,
	// Goals (#1572): reads for any viewer and the agents; writes are the Human's.
	"goal.create":          accessOperator,
	"goal.edit":            accessOperator,
	"goal.export":          accessReadOnly,
	"goal.get":             accessReadOnly,
	"goal.import":          accessOperator,
	"goal.list":            accessReadOnly,
	"goal.submitPlan":      accessOperator,
	"goal.setState":        accessOperator,
	"goal.linkTask":        accessOperator,
	"goal.unlinkTask":      accessOperator,
	"goal.prices":          accessReadOnly,
	"goal.setPrices":       accessOperator,
	"goal.criteriaResults": accessReadOnly,
	"goal.runCriteria":     accessOperator,
	"goal.passes":          accessReadOnly,
	"goal.outbound":        accessReadOnly,
	"actionClass.list":     accessReadOnly,
	"actionClass.set":      accessOperator,
	"actionClass.delete":   accessOperator,
	"goal.rules":           accessReadOnly,
	"goal.addRule":         accessOperator,
	"goal.deleteRule":      accessOperator,
	// Chief of Staff seat (#1589): digests for any viewer; proposals from the seat's run.
	"goal.digests": accessReadOnly,
	"goal.propose": accessOperator,
	// Draft seats (#1585 Support, #1586 Growth): drafts for any viewer; a draft
	// only from the seat's run.
	"goal.drafts": accessReadOnly,
	"goal.draft":  accessOperator,

	// Permissions & policy
	"permission.grants.list":   accessReadOnly,
	"permission.grants.revoke": accessOperator,
	"permission.revealHeredoc": accessOperator,
	"policy.get":               accessReadOnly,
	"policy.audit":             accessReadOnly,
	"policy.test":              accessReadOnly,

	// Plugins
	"plugin.list":         accessReadOnly,
	"plugin.get":          accessReadOnly,
	"plugin.builtins":     accessReadOnly,
	"plugin.commands":     accessReadOnly,
	"plugin.logs":         accessReadOnly,
	"plugin.panels":       accessReadOnly,
	"plugin.settings.get": accessReadOnly,
	"plugin.themes":       accessReadOnly,
	"plugin.view":         accessReadOnly,
	"plugin.call":         accessAdmin,
	"plugin.disable":      accessAdmin,
	"plugin.enable":       accessAdmin,
	"plugin.install":      accessAdmin,
	"plugin.link":         accessAdmin,
	"plugin.reload":       accessAdmin,
	"plugin.remove":       accessAdmin,
	"plugin.settings.set": accessAdmin,
	"plugin.update":       accessAdmin,

	// PR watches
	"pr.watches": accessReadOnly,
	"pr.watch":   accessOperator,
	"pr.unwatch": accessOperator,

	// Profiles
	"profile.list":           accessReadOnly,
	"profile.get":            accessReadOnly,
	"profile.check":          accessReadOnly,
	"profile.rolePack.check": accessReadOnly,
	"profile.create":         accessAdmin,
	"profile.update":         accessAdmin,
	"profile.delete":         accessAdmin,
	"profile.rolePack.apply": accessAdmin,

	// Providers
	"model.suggest":            accessReadOnly,
	"provider.list":            accessReadOnly,
	"provider.recipes":         accessReadOnly,
	"provider.dirSuggestions":  accessReadOnly,
	"provider.addFromRecipe":   accessAdmin,
	"provider.addInstance":     accessAdmin,
	"provider.updateInstance":  accessAdmin,
	"provider.clearCooldown":   accessAdmin,
	"provider.clearSecret":     accessAdmin,
	"provider.reload":          accessAdmin,
	"provider.setDefaultModel": accessAdmin,
	"provider.setEnv":          accessAdmin,
	"provider.setSecret":       accessAdmin,
	"provider.test":            accessAdmin,

	// Runs
	"run.list":              accessReadOnly,
	"run.attach":            accessReadOnly,
	"run.attachment":        accessReadOnly,
	"run.carriedSummary":    accessReadOnly,
	"run.health":            accessReadOnly,
	"run.listConfigOptions": accessReadOnly,
	"run.logs":              accessReadOnly,
	"run.pendingQuestions":  accessReadOnly,
	"runs.efficiency":       accessReadOnly,
	"run.start":             accessServiceOp,
	"run.stop":              accessServiceOp,
	"run.setConfigOption":   accessOperator,
	"run.setPermissionMode": accessOperator,
	"run.respondPermission": accessOperator,
	"run.answerPermission":  accessOperator,
	"run.answerQuestion":    accessOperator,
	"run.revealToolHeredoc": accessOperator,
	"runs.prune":            accessAdmin,

	// Sessions & skills
	"session.identify": accessServiceOp,
	"session.projects": accessReadOnly,
	"skill.list":       accessReadOnly,

	// Spaces
	"space.list":   accessReadOnly,
	"space.get":    accessReadOnly,
	"space.create": accessOperator,
	"space.delete": accessOperator,

	// Steward
	"steward.list":           accessReadOnly,
	"steward.get":            accessReadOnly,
	"steward.digest.get":     accessReadOnly,
	"steward.frame":          accessOperator,
	"steward.review":         accessOperator,
	"steward.cancel":         accessOperator,
	"steward.verdict.submit": accessOperator,
	"steward.label":          accessOperator,

	// Tasks
	"task.list":            accessReadOnly,
	"task.get":             accessReadOnly,
	"task.enqueueAudit":    accessReadOnly,
	"task.tree":            accessReadOnly,
	"task.diff":            accessReadOnly,
	"task.fileDiff":        accessReadOnly,
	"task.files":           accessReadOnly,
	"task.git":             accessReadOnly,
	"task.gitFocus":        accessReadOnly,
	"task.gitList":         accessReadOnly,
	"task.prCheckLog":      accessReadOnly,
	"task.prDetails":       accessReadOnly,
	"task.prDetailsFocus":  accessReadOnly,
	"task.prPreview":       accessReadOnly,
	"task.searchIndex":     accessReadOnly,
	"task.archivePreview":  accessReadOnly,
	"task.create":          accessServiceOp,
	"task.prompt":          accessServiceOp,
	"task.follow":          accessServiceOp,
	"task.unfollow":        accessServiceOp,
	"task.gitRefresh":      accessServiceOp,
	"task.archive":         accessOperator,
	"task.archiveFinished": accessOperator,
	"task.commit":          accessOperator,
	"task.createPr":        accessOperator,
	"task.move":            accessOperator,
	"task.push":            accessOperator,
	"task.restore":         accessOperator,
	"task.retrySetup":      accessOperator,
	"task.setBase":         accessOperator,
	"task.setBudget":       accessOperator,
	"task.setKeep":         accessOperator,
	"task.stage":           accessOperator,
	"task.stopTree":        accessOperator,
	"task.updateFromBase":  accessOperator,
	"task.updatePr":        accessOperator,

	// Terminals
	"terminal.list":   accessReadOnly,
	"terminal.attach": accessReadOnly,
	"terminal.create": accessOperator,
	"terminal.write":  accessOperator,
	"terminal.resize": accessOperator,
	"terminal.close":  accessOperator,

	// Tree & turn
	"tree.overview": accessReadOnly,
	"tree.read":     accessReadOnly,
	"tree.post":     accessServiceOp,
	"turn.undo":     accessOperator,

	// Usage
	"usage.learning": accessReadOnly,
	"usage.summary":  accessReadOnly,
	"usage.probe":    accessOperator,

	// Validation
	"validation.list":            accessReadOnly,
	"validation.get":             accessReadOnly,
	"validation.contract.get":    accessReadOnly,
	"validation.request":         accessServiceOp,
	"validation.contract.submit": accessOperator,
	"validation.verdict.submit":  accessOperator,

	// Workflows
	"workflow.list":       accessReadOnly,
	"workflow.get":        accessReadOnly,
	"workflow.runs":       accessReadOnly,
	"workflow.run":        accessServiceOp,
	"workflow.start":      accessServiceOp,
	"workflow.agentStart": accessServiceOp,
	"workflow.stop":       accessServiceOp,
	"workflow.retry":      accessServiceOp,
	"workflow.save":       accessAdmin,
	"workflow.delete":     accessAdmin,

	// Workspaces
	"workspace.list":              accessReadOnly,
	"workspace.get":               accessReadOnly,
	"workspace.branches":          accessReadOnly,
	"workspace.defaultBase":       accessReadOnly,
	"workspace.readiness":         accessReadOnly,
	"workspace.autoEnqueue.get":   accessReadOnly,
	"guardrail.get":               accessReadOnly,
	"guardrail.hits":              accessReadOnly,
	"guardrail.set":               accessOperator,
	"guardrail.allow":             accessOperator,
	"guardrail.revoke":            accessOperator,
	"workspace.autoEnqueue.set":   accessOperator,
	"workspace.agentContext.get":  accessReadOnly,
	"workspace.mode.get":          accessReadOnly,
	"workspace.permissions.get":   accessReadOnly,
	"workspace.policy.get":        accessReadOnly,
	"workspace.sshTarget.get":     accessReadOnly,
	"workspace.create":            accessOperator,
	"workspace.clone":             accessOperator,
	"workspace.clone.cancel":      accessOperator,
	"workspace.setDefaultBase":    accessOperator,
	"workspace.setScripts":        accessOperator,
	"workspace.agentContext.set":  accessOperator,
	"workspace.delete":            accessAdmin,
	"workspace.mode.applyPreset":  accessAdmin,
	"workspace.mode.override":     accessAdmin,
	"workspace.mode.set":          accessAdmin,
	"workspace.permissions.apply": accessAdmin,
	"workspace.policy.set":        accessAdmin,
	"workspace.sshTarget.set":     accessAdmin,
	"workspace.sshTarget.clear":   accessAdmin,

	// Conditional feature RPCs (relay, push, fleet)
	"relay.device.list":          accessReadOnly,
	"relay.device.approve":       accessAdmin,
	"relay.device.revoke":        accessAdmin,
	"relay.device.rename":        accessAdmin,
	"relay.device.window":        accessAdmin,
	"relay.offer.create":         accessAdmin,
	"relay.client.connect":       accessAdmin,
	"relay.host.url":             accessAdmin,
	"push.status":                accessReadOnly,
	"push.register":              accessOperator,
	"push.unregister":            accessOperator,
	"push.test":                  accessAdmin,
	"fleet.host.list":            accessReadOnly,
	"fleet.host.audit":           accessReadOnly,
	"fleet.host.route":           accessReadOnly,
	"fleet.host.invite":          accessAdmin,
	"fleet.host.add":             accessAdmin,
	"fleet.host.approve":         accessAdmin,
	"fleet.host.reject":          accessAdmin,
	"fleet.host.rename":          accessAdmin,
	"fleet.host.labels":          accessAdmin,
	"fleet.host.grant":           accessAdmin,
	"fleet.host.rm":              accessAdmin,
	"fleet.host.revoke":          accessAdmin,
	"fleet.host.enable_reverse":  accessAdmin,
	"fleet.host.disable_reverse": accessAdmin,
	"fleet.host.test":            accessAdmin,
}

// CheckMethodRole verifies whether role is permitted to call method when
// optional users and roles are enabled. Unlisted methods fail closed to admin.
func CheckMethodRole(role auth.Role, method string) error {
	req, ok := methodAccessTable[method]
	if !ok {
		req = accessAdmin
	}
	if req.allows(role) {
		return nil
	}
	return &rpcCodeError{
		code: codeForbidden,
		msg:  fmt.Sprintf("%s: role %q is not permitted (requires %s)", method, role, req.requiredLabel()),
	}
}

func (c *conn) checkRole(method string) error {
	if !c.rolesEnabled {
		return nil
	}
	if _, scoped := c.identity(); scoped {
		// Agent runs are already governed by RunScopedMethods and seatAdmission.
		return nil
	}
	if c.principal.Zero() {
		return &rpcCodeError{
			code: codeForbidden,
			msg:  fmt.Sprintf("%s: authentication required when roles are enabled", method),
		}
	}
	return CheckMethodRole(c.principal.Role, method)
}

// approvalActor returns the user attribution string for permission approvals
// when optional users and roles are enabled (e.g. "user:alice"), or "" when
// roles are off so single-user records remain unchanged.
func approvalActor(rc *requestContext) string {
	if rc == nil || rc.principal.Zero() {
		return ""
	}
	return rc.principal.ActorString()
}
