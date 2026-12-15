package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

// Role is the access level of an authenticated user or service account
// (Issue #1299, Discussion #1154). Roles are opt-in and off by default.
type Role string

const (
	// RoleReadOnly allows read/observation RPCs and CLI commands only.
	RoleReadOnly Role = "read-only"
	// RoleOperator allows day-to-day task, run, terminal, and approval operations,
	// but not daemon/config/provider/user/policy administration.
	RoleOperator Role = "operator"
	// RoleAdmin allows full daemon access, subject to existing local/human-only
	// and permission policy floors.
	RoleAdmin Role = "admin"
	// RoleServiceAccount is the single non-human automation account type: it may
	// read and trigger runs/workflows, but may never approve permissions, answer
	// human questions, manage grants, or administer the daemon.
	RoleServiceAccount Role = "service-account"
)

// AllRoles lists every valid Role value.
var AllRoles = []Role{RoleReadOnly, RoleOperator, RoleAdmin, RoleServiceAccount}

// ValidRole reports whether r is a recognized Role.
func ValidRole(r Role) bool {
	switch r {
	case RoleReadOnly, RoleOperator, RoleAdmin, RoleServiceAccount:
		return true
	default:
		return false
	}
}

// ParseRole parses a role string (case-sensitive canonical name).
func ParseRole(s string) (Role, error) {
	r := Role(strings.TrimSpace(s))
	if !ValidRole(r) {
		return "", fmt.Errorf("unknown role %q (expected read-only, operator, admin, or service-account)", s)
	}
	return r, nil
}

// ValidUsername reports whether name is a valid user or service-account name:
// 1..64 ASCII characters starting with [a-z0-9] and containing only [a-z0-9._-].
func ValidUsername(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !isAlphaNum {
				return false
			}
			continue
		}
		if !isAlphaNum && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// Principal identifies the authenticated caller of a request when optional
// users and roles are enabled. The zero Principal represents the implicit
// single-user owner when roles are off.
type Principal struct {
	Name string `json:"name,omitempty"`
	Role Role   `json:"role,omitempty"`
}

// Zero reports whether p is the unset (single-user / unattributed) principal.
func (p Principal) Zero() bool {
	return p.Name == "" && p.Role == ""
}

// IsServiceAccount reports whether p is a service account.
func (p Principal) IsServiceAccount() bool {
	return p.Role == RoleServiceAccount
}

// ActorString returns a stable attribution label for audit logs and approvals:
// "service:<name>" for service accounts, "user:<name>" for human users, or ""
// for the zero Principal.
func (p Principal) ActorString() string {
	if p.Name == "" {
		return ""
	}
	if p.Role == RoleServiceAccount {
		return "service:" + p.Name
	}
	return "user:" + p.Name
}

// UserTokenPrefix prefixes generated user and service-account bearer tokens so
// they are visually distinct from the daemon's standing hex token.
const (
	UserTokenPrefix           = "smind_u_"
	ServiceAccountTokenPrefix = "smind_sa_"
)

// HashToken returns the lowercase SHA-256 hex digest of a bearer token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// ValidateTokenHash checks that h is a 64-character lowercase hex SHA-256 digest.
func ValidateTokenHash(h string) error {
	if len(h) != 64 {
		return fmt.Errorf("tokenHash must be a 64-character lowercase hex SHA-256 digest")
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return fmt.Errorf("tokenHash must be lowercase hex")
		}
	}
	return nil
}

// GenerateUserToken mints a random 256-bit bearer token for role and returns
// both the plaintext token (shown once to the admin) and its SHA-256 hex hash
// (stored in config.yaml).
func GenerateUserToken(role Role) (raw, hash string, err error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate user token: %w", err)
	}
	prefix := UserTokenPrefix
	if role == RoleServiceAccount {
		prefix = ServiceAccountTokenPrefix
	}
	raw = prefix + hex.EncodeToString(b)
	return raw, HashToken(raw), nil
}

// User is one configured user or service account entry.
type User struct {
	Name         string
	Role         Role
	PasswordHash string
	TokenHash    string
	Disabled     bool
}

// UserDirectory holds the opt-in user roster and authenticates passwords and
// bearer tokens against it. A nil or disabled directory is a no-op (single-user
// mode).
type UserDirectory struct {
	enabled bool
	users   []User
	byName  map[string]User
}

// NewUserDirectory constructs a UserDirectory from the given enabled flag and
// user entries.
func NewUserDirectory(enabled bool, users []User) *UserDirectory {
	d := &UserDirectory{
		enabled: enabled,
		byName:  make(map[string]User, len(users)),
	}
	for _, u := range users {
		d.users = append(d.users, u)
		d.byName[u.Name] = u
	}
	return d
}

// Enabled reports whether optional users and roles are turned on.
func (d *UserDirectory) Enabled() bool {
	return d != nil && d.enabled
}

// HasPasswordUser reports whether at least one active human user has a password
// hash configured.
func (d *UserDirectory) HasPasswordUser() bool {
	if !d.Enabled() {
		return false
	}
	for _, u := range d.users {
		if !u.Disabled && u.Role != RoleServiceAccount && u.PasswordHash != "" {
			return true
		}
	}
	return false
}

// HasActiveUser reports whether at least one non-disabled user with a credential
// is configured.
func (d *UserDirectory) HasActiveUser() bool {
	if !d.Enabled() {
		return false
	}
	for _, u := range d.users {
		if !u.Disabled && (u.PasswordHash != "" || u.TokenHash != "") {
			return true
		}
	}
	return false
}

// Lookup returns the configured user with the given name, if present.
func (d *UserDirectory) Lookup(name string) (User, bool) {
	if d == nil {
		return User{}, false
	}
	u, ok := d.byName[name]
	return u, ok
}

// AuthenticatePassword verifies username + password against the directory.
// Service accounts cannot log in with a password (they use bearer tokens only).
func (d *UserDirectory) AuthenticatePassword(username, password string) (Principal, bool) {
	if !d.Enabled() || username == "" || password == "" {
		return Principal{}, false
	}
	u, ok := d.byName[username]
	if !ok || u.Disabled || u.Role == RoleServiceAccount || u.PasswordHash == "" {
		return Principal{}, false
	}
	if !CheckPassword(u.PasswordHash, password) {
		return Principal{}, false
	}
	return Principal{Name: u.Name, Role: u.Role}, true
}

// AuthenticateToken verifies a raw bearer token against every active user's
// SHA-256 tokenHash in constant time.
func (d *UserDirectory) AuthenticateToken(raw string) (Principal, bool) {
	if !d.Enabled() || raw == "" || len(raw) > 256 {
		return Principal{}, false
	}
	gotHash := []byte(HashToken(raw))
	var matched Principal
	found := false
	for _, u := range d.users {
		if u.Disabled || u.TokenHash == "" {
			continue
		}
		if subtle.ConstantTimeCompare(gotHash, []byte(u.TokenHash)) == 1 {
			matched = Principal{Name: u.Name, Role: u.Role}
			found = true
		}
	}
	return matched, found
}
