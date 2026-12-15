package config

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/auth"
)

// AuthConfig configures optional multi-user access control and roles
// (Issue #1299, Discussion #1154). Off by default: when Enabled is false,
// single-user behaviour is unchanged.
type AuthConfig struct {
	// Enabled turns on user authentication and role checks. Default false.
	Enabled bool `yaml:"enabled"`
	// Users is the opt-in roster of human users and service accounts.
	Users []AuthUserConfig `yaml:"users,omitempty"`
}

// AuthUserConfig is one user or service-account entry in config.yaml.
type AuthUserConfig struct {
	Name         string `yaml:"name"`
	Role         string `yaml:"role"`
	PasswordHash string `yaml:"passwordHash,omitempty"`
	TokenHash    string `yaml:"tokenHash,omitempty"`
	Disabled     bool   `yaml:"disabled,omitempty"`
}

// Validate checks AuthConfig for syntax and invariant errors.
func (a AuthConfig) Validate() error {
	seen := make(map[string]bool, len(a.Users))
	active := 0
	for i, u := range a.Users {
		if !auth.ValidUsername(u.Name) {
			return fmt.Errorf("auth.users[%d].name %q: must be 1..64 lowercase ASCII chars starting with [a-z0-9] and containing only [a-z0-9._-]", i, u.Name)
		}
		if seen[u.Name] {
			return fmt.Errorf("auth.users: duplicate user %q", u.Name)
		}
		seen[u.Name] = true
		role, err := auth.ParseRole(u.Role)
		if err != nil {
			return fmt.Errorf("auth.users[%q].role: %w", u.Name, err)
		}
		if u.PasswordHash != "" {
			if role == auth.RoleServiceAccount {
				return fmt.Errorf("auth.users[%q]: service-account cannot use passwordHash (use tokenHash)", u.Name)
			}
			if err := auth.ValidateHash(u.PasswordHash); err != nil {
				return fmt.Errorf("auth.users[%q].passwordHash: %w", u.Name, err)
			}
		}
		if u.TokenHash != "" {
			if err := auth.ValidateTokenHash(u.TokenHash); err != nil {
				return fmt.Errorf("auth.users[%q].tokenHash: %w", u.Name, err)
			}
		}
		if a.Enabled && !u.Disabled && u.PasswordHash == "" && u.TokenHash == "" {
			return fmt.Errorf("auth.users[%q]: must set passwordHash or tokenHash", u.Name)
		}
		if !u.Disabled {
			active++
		}
	}
	if a.Enabled && active == 0 {
		return fmt.Errorf("auth.enabled is true but no active users are configured; add a user with `smind user add`")
	}
	return nil
}

// Directory builds an *auth.UserDirectory from this AuthConfig.
func (a AuthConfig) Directory() *auth.UserDirectory {
	users := make([]auth.User, 0, len(a.Users))
	for _, u := range a.Users {
		users = append(users, auth.User{
			Name:         u.Name,
			Role:         auth.Role(u.Role),
			PasswordHash: u.PasswordHash,
			TokenHash:    u.TokenHash,
			Disabled:     u.Disabled,
		})
	}
	return auth.NewUserDirectory(a.Enabled, users)
}

// UpsertAuthUser adds or updates a user entry under auth.users in config.yaml,
// preserving existing YAML comments and unrelated sections.
func UpsertAuthUser(u AuthUserConfig) error {
	return mutate(func(root *yaml.Node) error {
		if err := refuseAnchored(root, "auth.users"); err != nil {
			return err
		}
		seq := ensureAuthUsersSeq(root)
		node := encodeAuthUserNode(u)
		for i, item := range seq.Content {
			if item.Kind == yaml.MappingNode {
				if _, nv := mapGet(item, "name"); nv != nil && nv.Value == u.Name {
					seq.Content[i] = node
					return nil
				}
			}
		}
		seq.Content = append(seq.Content, node)
		return nil
	})
}

// RemoveAuthUser removes the named user from auth.users in config.yaml.
// Returns an error if the user is not found.
func RemoveAuthUser(name string) error {
	return mutate(func(root *yaml.Node) error {
		if err := refuseAnchored(root, "auth.users"); err != nil {
			return err
		}
		_, authNode := mapGet(root, "auth")
		if authNode == nil || authNode.Kind != yaml.MappingNode {
			return fmt.Errorf("user %q not found", name)
		}
		_, seq := mapGet(authNode, "users")
		if seq == nil || seq.Kind != yaml.SequenceNode {
			return fmt.Errorf("user %q not found", name)
		}
		for i, item := range seq.Content {
			if item.Kind == yaml.MappingNode {
				if _, nv := mapGet(item, "name"); nv != nil && nv.Value == name {
					seq.Content = append(seq.Content[:i], seq.Content[i+1:]...)
					return nil
				}
			}
		}
		return fmt.Errorf("user %q not found", name)
	})
}

func ensureAuthUsersSeq(root *yaml.Node) *yaml.Node {
	_, authNode := mapGet(root, "auth")
	if authNode == nil || authNode.Kind != yaml.MappingNode {
		authNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setNode(root, []string{"auth"}, authNode)
		_, authNode = mapGet(root, "auth")
	}
	_, seq := mapGet(authNode, "users")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		seq = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		setNode(authNode, []string{"users"}, seq)
		_, seq = mapGet(authNode, "users")
	}
	return seq
}

func encodeAuthUserNode(u AuthUserConfig) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	addStr := func(k, v string) {
		if v == "" {
			return
		}
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v},
		)
	}
	addStr("name", u.Name)
	addStr("role", u.Role)
	addStr("passwordHash", u.PasswordHash)
	addStr("tokenHash", u.TokenHash)
	if u.Disabled {
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "disabled"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"},
		)
	}
	return m
}
