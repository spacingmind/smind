package accounts

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Account is a typed view of a store.Account, with credential_data decoded
// into its APIKey credential.
type Account struct {
	ID             int64
	Provider       string
	Label          string
	CredentialType string
	// Models are path.Match globs of the models this account serves
	// (empty = no list); see MatchesModel.
	Models    []string
	CreatedAt time.Time
	UpdatedAt time.Time
	APIKey    *APIKeyCredential
}

// Notifier receives account lifecycle notifications: update after
// rename/credential swap, remove after delete. Called synchronously from the
// Registry method that made the change, after the underlying store write
// committed; implementations must not block.
type Notifier interface {
	NotifyAccountUpdated(a store.Account)
	NotifyAccountRemoved(id int64)
}

// Registry is a typed API-key accounts registry backed by a *store.Store.
type Registry struct {
	store *store.Store

	notifierMu sync.Mutex
	notifier   Notifier

	credHookMu       sync.Mutex
	credReplacedHook func(accountID int64)
}

// New returns a Registry backed by s.
func New(s *store.Store) *Registry {
	return &Registry{store: s}
}

// SetNotifier registers n. Nil-safe, matching profiles.Registry.SetNotifier.
func (r *Registry) SetNotifier(n Notifier) {
	if r == nil {
		return
	}
	r.notifierMu.Lock()
	r.notifier = n
	r.notifierMu.Unlock()
}

func (r *Registry) getNotifier() Notifier {
	if r == nil {
		return nil
	}
	r.notifierMu.Lock()
	n := r.notifier
	r.notifierMu.Unlock()
	return n
}

// SetCredentialReplacedHook registers fn, called with the account id after a
// successful ReplaceCredential. Nil-safe; a nil fn clears the hook.
func (r *Registry) SetCredentialReplacedHook(fn func(accountID int64)) {
	if r == nil {
		return
	}
	r.credHookMu.Lock()
	r.credReplacedHook = fn
	r.credHookMu.Unlock()
}

func (r *Registry) getCredentialReplacedHook() func(accountID int64) {
	if r == nil {
		return nil
	}
	r.credHookMu.Lock()
	fn := r.credReplacedHook
	r.credHookMu.Unlock()
	return fn
}

// AddAPIKey creates a new api_key account.
func (r *Registry) AddAPIKey(provider, label, key string) (store.Account, error) {
	return r.AddAPIKeyWithBaseURL(provider, label, key, "")
}

// AddAPIKeyWithBaseURL creates a new api_key account whose credential
// carries an upstream base_url override ("" = provider default). The URL
// is validated by ValidateBaseURL (https anywhere, http loopback only).
func (r *Registry) AddAPIKeyWithBaseURL(provider, label, key, baseURL string) (store.Account, error) {
	if err := ValidateBaseURL(baseURL); err != nil {
		return store.Account{}, err
	}
	data, err := json.Marshal(APIKeyCredential{Key: key, BaseURL: baseURL})
	if err != nil {
		return store.Account{}, fmt.Errorf("marshal api key credential: %w", err)
	}
	return r.store.CreateAccount(store.Account{
		Provider:       provider,
		Label:          label,
		CredentialType: CredentialTypeAPIKey,
		CredentialData: string(data),
	})
}

// AddWithCredential creates a new API-key account whose credential is parsed
// via ParseCredential.
func (r *Registry) AddWithCredential(provider, label, credential, baseURL string) (store.Account, error) {
	return r.AddWithCredentialModels(provider, label, credential, baseURL, nil)
}

// AddWithCredentialModels is AddWithCredential plus a model-glob list (see
// ValidateModels; empty = no list).
func (r *Registry) AddWithCredentialModels(provider, label, credential, baseURL string, models []string) (store.Account, error) {
	credentialType, credentialData, err := r.ParseCredential(credential, baseURL)
	if err != nil {
		return store.Account{}, err
	}
	modelsJSON, err := EncodeModels(models)
	if err != nil {
		return store.Account{}, err
	}
	return r.store.CreateAccount(store.Account{
		Provider:       provider,
		Label:          label,
		CredentialType: credentialType,
		CredentialData: credentialData,
		Models:         modelsJSON,
	})
}

// SetModels replaces the account's model globs (empty clears), firing
// NotifyAccountUpdated on success. Globs are validated by ValidateModels.
func (r *Registry) SetModels(id int64, models []string) (store.Account, error) {
	modelsJSON, err := EncodeModels(models)
	if err != nil {
		return store.Account{}, err
	}
	updated, err := r.store.SetAccountModels(id, modelsJSON)
	if err != nil {
		return store.Account{}, err
	}
	if n := r.getNotifier(); n != nil {
		n.NotifyAccountUpdated(updated)
	}
	return updated, nil
}

// ParseCredential parses an API-key credential and validates baseURL.
// OAuth JSON payloads (containing refresh_token) are rejected.
func (r *Registry) ParseCredential(credential, baseURL string) (credentialType, credentialData string, err error) {
	baseURL = strings.TrimSpace(baseURL)
	var maybeOAuth struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal([]byte(credential), &maybeOAuth); err == nil && maybeOAuth.RefreshToken != "" {
		return "", "", fmt.Errorf("subscription OAuth credentials are not supported; provide an API key")
	}

	if err := ValidateBaseURL(baseURL); err != nil {
		return "", "", err
	}
	data, err := json.Marshal(APIKeyCredential{Key: strings.TrimSpace(credential), BaseURL: baseURL})
	if err != nil {
		return "", "", fmt.Errorf("marshal api key credential: %w", err)
	}
	return CredentialTypeAPIKey, string(data), nil
}

// Rename relabels the account with the given id, firing NotifyAccountUpdated
// on success.
func (r *Registry) Rename(id int64, label string) (store.Account, error) {
	if strings.TrimSpace(label) == "" {
		return store.Account{}, fmt.Errorf("label is required")
	}
	updated, err := r.store.RenameAccount(id, label)
	if err != nil {
		return store.Account{}, err
	}
	if n := r.getNotifier(); n != nil {
		n.NotifyAccountUpdated(updated)
	}
	return updated, nil
}

// ReplaceCredential swaps the account's API-key credential, firing the
// credential-replaced hook and then NotifyAccountUpdated on success.
func (r *Registry) ReplaceCredential(id int64, credential, baseURL string) (store.Account, error) {
	if strings.TrimSpace(credential) == "" {
		return store.Account{}, fmt.Errorf("credential is required")
	}
	credentialType, credentialData, err := r.ParseCredential(credential, baseURL)
	if err != nil {
		return store.Account{}, err
	}
	updated, err := r.store.ReplaceAccountCredential(id, credentialType, credentialData)
	if err != nil {
		return store.Account{}, err
	}
	if fn := r.getCredentialReplacedHook(); fn != nil {
		fn(id)
	}
	if n := r.getNotifier(); n != nil {
		n.NotifyAccountUpdated(updated)
	}
	return updated, nil
}

// Delete permanently removes the account and everything referencing it,
// firing NotifyAccountRemoved on success.
func (r *Registry) Delete(id int64) error {
	if err := r.store.DeleteAccount(id); err != nil {
		return err
	}
	if n := r.getNotifier(); n != nil {
		n.NotifyAccountRemoved(id)
	}
	return nil
}

// Get returns the account with the given id, with its credential decoded.
func (r *Registry) Get(id int64) (Account, error) {
	a, err := r.store.GetAccount(id)
	if err != nil {
		return Account{}, err
	}
	return decodeAccount(a)
}

// List returns all accounts, with credentials decoded.
func (r *Registry) List() ([]Account, error) {
	stored, err := r.store.ListAccounts()
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, 0, len(stored))
	for _, a := range stored {
		decoded, err := decodeAccount(a)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, decoded)
	}
	return accounts, nil
}

func decodeAccount(a store.Account) (Account, error) {
	out := Account{
		ID:             a.ID,
		Provider:       a.Provider,
		Label:          a.Label,
		CredentialType: a.CredentialType,
		CreatedAt:      a.CreatedAt,
		UpdatedAt:      a.UpdatedAt,
	}
	if a.Models != "" {
		if err := json.Unmarshal([]byte(a.Models), &out.Models); err != nil {
			return Account{}, fmt.Errorf("decode models for account %d: %w", a.ID, err)
		}
	}
	switch a.CredentialType {
	case CredentialTypeAPIKey:
		var cred APIKeyCredential
		if err := json.Unmarshal([]byte(a.CredentialData), &cred); err != nil {
			return Account{}, fmt.Errorf("decode api key credential for account %d: %w", a.ID, err)
		}
		out.APIKey = &cred
	default:
		return Account{}, fmt.Errorf("account %d: unknown credential type %q", a.ID, a.CredentialType)
	}
	return out, nil
}
