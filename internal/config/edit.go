package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/securefile"
)

// This file is `smind config get|set|unset` (ADR-0031 D10): a node-level YAML
// edit, so comments, key order and unrelated sections of a hand-written
// config.yaml survive. Only the keys in knownKeys can be edited; everything
// else is rejected rather than silently written (a typo in config.yaml is a
// setting that never applies).

type keyKind int

const (
	kindInt keyKind = iota
	kindString
	kindList
	kindSecret // passwordHash: never printed, only removable here
	kindModel  // a model id, validated by ValidateModelName
	kindBool
)

type keyInfo struct {
	kind keyKind
	help string
}

var knownKeys = map[string]keyInfo{
	"server.port":         {kindInt, "TCP port of the default listen address (4648)"},
	"server.listen":       {kindString, "host:port to bind; a non-loopback host needs a password (smind set-password)"},
	"server.hostnames":    {kindList, "extra Host header names, comma separated; a leading . matches subdomains"},
	"server.passwordHash": {kindSecret, "set with `smind set-password`; shown only as <set>"},
	"worktrees.root":      {kindString, "absolute folder task worktrees are created under (~ ok); default <smind home>/worktrees; new tasks only"},
	"automations.enabled": {kindBool, "turn the automations engine on (cron schedules, CI failure signals); default false"},
	"automations.paused":  {kindBool, "pause the engine: signals are recorded as paused and nothing fires; default false"},
	"plugins.enabled":     {kindBool, "turn the plugin system on (each plugin still needs its consent); default false"},
	"fleet.enabled":       {kindBool, "turn the fleet layer on (peer hosts; restart to apply); default false"},
	"tools.validation":    {kindBool, "optional tool set (see smind tools): agents get the validation tools; default false"},
	"tools.builderGate":   {kindBool, "optional tool set (see smind tools): a finished change must pass the workspace's gate command; default false"},
	"tools.autoEnqueue":   {kindBool, "optional tool set (see smind tools): validated pull requests enter the merge queue by themselves; default false"},
	"tools.handoffs":      {kindBool, "optional tool set (see smind tools): agents get the structured handoff tools; default false"},
	"tools.goals":         {kindBool, "optional tool set (see smind tools): agents get the goal tools and the goal runner may start runs; default false"},
	"tools.supervision":   {kindBool, "optional tool set (see smind tools): agents get run-health, line-stop and Inbox tools, and supervisors get nudges; default false"},
	"tools.memory":        {kindBool, "optional tool set (see smind tools): agents read and write notes that later chats start with; default false"},
	"tools.knowledge":     {kindBool, "optional tool set (see smind tools): agents search the workspace's indexed docs; default false"},
	"tools.terminals":     {kindBool, "lifts a protection (see smind tools): agents use terminals and dev scripts in their own task tree; default false"},
	"tools.treeChannel":   {kindBool, "optional tool set (see smind tools): agents of one task tree share a message channel; default false"},
	"tools.seatRules":     {kindBool, "optional tool set (see smind tools): profiles limit which agents a seat may start and require a brief; default false"},
	"tools.dictation":     {kindBool, "optional tool set (see smind tools): a microphone button in the prompt box; default false"},
	"tools.fullAuto":      {kindBool, "lifts a protection (see smind tools): agents may use modes that approve tool calls without asking you; default false"},
	"tools.anyWorkspace":  {kindBool, "lifts a protection (see smind tools): agents may create tasks in your other workspaces and read all archived history; default false"},
	"tools.autoContinue":  {kindBool, "lifts a protection (see smind tools): agents may continue a task that a restart interrupted mid-change; default false"},
	"auth.enabled":        {kindBool, "turn on optional multi-user roles (read-only, operator, admin, service-account; restart to apply); default false"},

	"tools.permissionAnswers": {kindBool, "lifts a protection (see smind tools): an agent may allow once or deny requests from descendant tasks; default false"},
	"tools.workspaces":        {kindBool, "lifts a protection (see smind tools): an agent may add Git workspaces and rename or remove idle agent-created workspaces and their task history; default false"},
}

func init() {
	// providers.<id>.defaultModel (ADR-0025 follow-up): one key per provider.
	for _, id := range DefaultModelProviders {
		knownKeys["providers."+id+".defaultModel"] = keyInfo{kindModel, "model a " + id + " run uses when none is given (e.g. sonnet); unset = the provider's own default"}
	}
}

// KnownKeys lists the editable keys, sorted, for help and error messages.
func KnownKeys() []string {
	keys := make([]string, 0, len(knownKeys))
	for k := range knownKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func lookupKey(path string) (keyInfo, error) {
	ki, ok := knownKeys[path]
	if !ok {
		return keyInfo{}, fmt.Errorf("unknown config key %q (known keys: %s)", path, strings.Join(KnownKeys(), ", "))
	}
	return ki, nil
}

// Get returns the value of one known key as stored in config.yaml: a scalar,
// a comma-joined list, or "" when it is not set. passwordHash is reported as
// "<set>" / "" and never returned. Environment overrides are not applied; the
// caller may mention them.
func Get(path string) (string, error) {
	ki, err := lookupKey(path)
	if err != nil {
		return "", err
	}
	root, err := readDoc()
	if err != nil {
		return "", err
	}
	n := find(root, strings.Split(path, "."))
	if n == nil {
		return "", nil
	}
	switch {
	case ki.kind == kindSecret:
		return "<set>", nil
	case n.Kind == yaml.SequenceNode:
		parts := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			parts = append(parts, c.Value)
		}
		return strings.Join(parts, ","), nil
	}
	return n.Value, nil
}

// GetAll returns every known key with its stored value (see Get), in key order.
func GetAll() ([][2]string, error) {
	var out [][2]string
	for _, k := range KnownKeys() {
		v, err := Get(k)
		if err != nil {
			return nil, err
		}
		out = append(out, [2]string{k, v})
	}
	return out, nil
}

// Set writes one known key. The value is validated for the key's type, and the
// resulting file must still load. passwordHash cannot be set here: it is
// written only by SetPasswordHash, from a password that passed the strength
// rules.
func Set(path, value string) error {
	ki, err := lookupKey(path)
	if err != nil {
		return err
	}
	var node *yaml.Node
	switch ki.kind {
	case kindSecret:
		return fmt.Errorf("%s cannot be set directly; run `smind set-password`", path)
	case kindInt:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%s: %q is not a valid port (1-65535)", path, value)
		}
		node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
	case kindModel:
		v := strings.TrimSpace(value)
		if v == "" {
			return fmt.Errorf("%s: empty value (use `smind config unset %s` to remove it)", path, path)
		}
		if err := ValidateModelName(v); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
	case kindString:
		v := strings.TrimSpace(value)
		if v == "" {
			return fmt.Errorf("%s: empty value (use `smind config unset %s` to remove it)", path, path)
		}
		node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
	case kindList:
		node = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, h := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
			h = strings.ToLower(h)
			if err := ValidateHostname(h); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: h})
		}
		if len(node.Content) == 0 {
			return fmt.Errorf("%s: no hostnames given (use `smind config unset %s` to clear)", path, path)
		}
	case kindBool:
		v := strings.ToLower(strings.TrimSpace(value))
		if v != "true" && v != "false" {
			return fmt.Errorf("%s: %q is not true or false", path, value)
		}
		node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: v}
	}
	return mutate(func(root *yaml.Node) error {
		if err := refuseAnchored(root, path); err != nil {
			return err
		}
		setNode(root, strings.Split(path, "."), node)
		return nil
	})
}

// Unset removes one known key (so its default applies again). Removing a key
// that is not set is not an error.
func Unset(path string) error {
	if _, err := lookupKey(path); err != nil {
		return err
	}
	return mutate(func(root *yaml.Node) error {
		if err := refuseAnchored(root, path); err != nil {
			return err
		}
		removeNode(root, strings.Split(path, "."))
		return nil
	})
}

// SetProviderDefaultModel sets (or, for a blank model, clears)
// providers.<provider>.defaultModel through exactly the code path of
// `smind config set/unset`: same validation, comment-preserving edit and
// atomic write. provider must be one of DefaultModelProviders.
func SetProviderDefaultModel(provider, model string) error {
	known := false
	for _, id := range DefaultModelProviders {
		if id == provider {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("unknown provider %q", provider)
	}
	key := "providers." + provider + ".defaultModel"
	if strings.TrimSpace(model) == "" {
		return Unset(key)
	}
	return Set(key, model)
}

// SetPasswordHash stores a bcrypt hash as server.passwordHash.
func SetPasswordHash(hash string) error {
	if !strings.HasPrefix(hash, "$2") {
		return fmt.Errorf("refusing to store something that is not a bcrypt hash")
	}
	return mutate(func(root *yaml.Node) error {
		setNode(root, []string{"server", "passwordHash"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: hash})
		return nil
	})
}

// mutate reads config.yaml (an absent file is an empty document), applies fn,
// refuses the change when the result would not load, and rewrites the file
// atomically with owner-only permissions.
//
// editMu serialises the read-modify-write for every writer inside this
// process (the config.set RPC, provider.setDefaultModel, set-password), so two
// of them cannot lose each other's change (ADR-0062). A second process or an
// editor is a separate writer the daemon cannot lock; the atomic rename keeps
// the file whole.
func mutate(fn func(root *yaml.Node) error) error {
	editMu.Lock()
	defer editMu.Unlock()
	root, err := readDoc()
	if err != nil {
		return err
	}
	if err := fn(root); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return err
	}
	// The edited file must still be valid configuration (checked on the file
	// contents alone: env overrides must not mask or cause an error here).
	cfg := Default()
	if err := yaml.Unmarshal(buf.Bytes(), &cfg); err != nil {
		return fmt.Errorf("the edited config would not parse: %w", err)
	}
	if err := validateServer(cfg.Server); err != nil {
		return err
	}
	if err := cfg.Auth.Validate(); err != nil {
		return err
	}
	return writeAtomic(Path(), buf.Bytes())
}

var editMu sync.Mutex

func readDoc() (*yaml.Node, error) {
	data, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		data = nil
	} else if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var doc yaml.Node
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", Path(), err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config %s: the top level must be a mapping", Path())
	}
	return doc.Content[0], nil
}

func mapGet(m *yaml.Node, key string) (k, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// refuseAnchored refuses an edit that would walk through, replace or remove a
// YAML anchor or alias on the way to path: the rewrite would silently drop what
// the alias shares (`automations: *x` becomes an empty section) or leave an
// alias pointing at nothing. The person edits such a file by hand.
func refuseAnchored(root *yaml.Node, path string) error {
	cur := root
	for _, p := range strings.Split(path, ".") {
		if cur == nil || cur.Kind != yaml.MappingNode {
			return nil
		}
		if k, _ := mapGet(cur, "<<"); k != nil {
			return fmt.Errorf("%s: config.yaml uses a YAML merge key here; edit the file by hand", path)
		}
		_, v := mapGet(cur, p)
		if v == nil {
			return nil
		}
		if v.Kind == yaml.AliasNode || v.Anchor != "" {
			return fmt.Errorf("%s: config.yaml uses a YAML anchor or alias here; edit the file by hand", path)
		}
		cur = v
	}
	return nil
}

func find(root *yaml.Node, path []string) *yaml.Node {
	cur := root
	for _, p := range path {
		if cur == nil || cur.Kind != yaml.MappingNode {
			return nil
		}
		_, cur = mapGet(cur, p)
	}
	return cur
}

// setNode sets path under root to val, creating mappings as needed. An
// existing value node is updated in place so its comments stay attached.
func setNode(root *yaml.Node, path []string, val *yaml.Node) {
	cur := root
	for i, p := range path {
		k, v := mapGet(cur, p)
		last := i == len(path)-1
		switch {
		case last && v != nil:
			val.HeadComment, val.LineComment, val.FootComment = v.HeadComment, v.LineComment, v.FootComment
			*v = *val
			return
		case last:
			cur.Content = append(cur.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p}, val)
			return
		case v != nil && v.Kind == yaml.MappingNode:
			cur = v
		default:
			_ = k
			child := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if v != nil { // replace a non-mapping (e.g. `server: null`)
				*v = *child
				cur = v
			} else {
				cur.Content = append(cur.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p}, child)
				cur = child
			}
		}
	}
}

func removeNode(root *yaml.Node, path []string) {
	cur := root
	for i, p := range path {
		if cur == nil || cur.Kind != yaml.MappingNode {
			return
		}
		if i == len(path)-1 {
			for j := 0; j+1 < len(cur.Content); j += 2 {
				if cur.Content[j].Value == p {
					cur.Content = append(cur.Content[:j], cur.Content[j+2:]...)
					return
				}
			}
			return
		}
		_, cur = mapGet(cur, p)
	}
}

// writeAtomic writes data to a private temp file next to path and renames it
// into place, so a crash never leaves a truncated config.yaml and two
// concurrent edits never share a temp file. The file is owner-only (it may
// hold the password hash) from its first byte. A symlinked config.yaml (a
// dotfile manager) is edited through the link, not replaced by a regular file.
func writeAtomic(path string, data []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config.yaml.*") // created 0600
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	tmp := f.Name()
	cleanup := func() { _ = f.Close(); _ = os.Remove(tmp) }
	if err := securefile.Restrict(tmp); err != nil {
		cleanup()
		return fmt.Errorf("write config: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write config: %w", err)
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("write config: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}
