package server

// workspaces.go — persisted relay-host enrollment for the relay: one JSON
// file mapping relay host id -> secret hash (ADR-0011: the raw secret is
// printed once at creation and never stored) plus optional timestamps for
// inactive-host GC (P15). Kept deliberately file-based and small; the relay
// is a self-hosted single-process service. The file is still named
// workspaces.json (its historical name; stored data is not renamed —
// ADR-0031 D12), and its keys are relay host ids.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/relay/admission"
	"github.com/spacingmind/smind/internal/securefile"
)

// ErrHostCapReached is returned by liveHostStore.add when the global host
// capacity is full.
var ErrHostCapReached = errors.New("relay host store: global host cap reached")

type hostRecord struct {
	SecretHash     []byte    `json:"secret_hash"`
	CreatedAt      time.Time `json:"created_at,omitempty"`
	LastAdmittedAt time.Time `json:"last_admitted_at,omitempty"`
}

type hostStore struct {
	path string
}

func newHostStore(dir string) hostStore {
	return hostStore{path: filepath.Join(dir, "workspaces.json")}
}

// load reads all enrolled relay hosts. A missing file is an empty store.
func (s hostStore) load() (map[string]hostRecord, error) {
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return map[string]hostRecord{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("relay host store: read: %w", err)
	}
	var m map[string]hostRecord
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("relay host store: parse %s: %w", s.path, err)
	}
	if m == nil {
		m = map[string]hostRecord{}
	}
	return m, nil
}

// save writes the store back atomically (temp + rename) with mode 0600.
func (s hostStore) save(records map[string]hostRecord) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("relay host store: marshal: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("relay host store: mkdir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := securefile.WriteFile(tmp, data); err != nil {
		return fmt.Errorf("relay host store: write: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("relay host store: rename: %w", err)
	}
	return nil
}

// enroll creates a new relay host with a fresh 256-bit secret and returns
// the raw secret exactly once (never retrievable again).
func (s hostStore) enroll(id string) (secret []byte, err error) {
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	if _, exists := records[id]; exists {
		return nil, fmt.Errorf("relay host %q already enrolled", id)
	}
	host, secret, err := admission.NewWorkspace(id)
	if err != nil {
		return nil, err
	}
	records[id] = hostRecord{SecretHash: host.SecretHash}
	if err := s.save(records); err != nil {
		return nil, err
	}
	return secret, nil
}

// verifier returns an admission.Verifier seeded with every enrolled
// relay host, for the running relay server.
func (s hostStore) verifier() (*admission.Verifier, error) {
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	v := admission.NewVerifier()
	for id, rec := range records {
		v.Register(admission.Workspace{ID: id, SecretHash: rec.SecretHash})
	}
	return v, nil
}

// list returns the enrolled relay host ids (sorted by the caller).
func (s hostStore) list() ([]string, error) {
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	return ids, nil
}

// remove deletes a relay host; its secret stops admitting once the relay
// restarts (the verifier is seeded from the store at startup).
func (s hostStore) remove(id string) error {
	records, err := s.load()
	if err != nil {
		return err
	}
	if _, exists := records[id]; !exists {
		return fmt.Errorf("relay host %q is not enrolled", id)
	}
	delete(records, id)
	return s.save(records)
}

// rotate replaces a relay host's secret with a fresh 256-bit one and returns
// the new raw secret exactly once. The old secret no longer admits once the
// relay restarts.
func (s hostStore) rotate(id string) (secret []byte, err error) {
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	rec, exists := records[id]
	if !exists {
		return nil, fmt.Errorf("relay host %q is not enrolled", id)
	}
	host, secret, err := admission.NewWorkspace(id)
	if err != nil {
		return nil, err
	}
	rec.SecretHash = host.SecretHash
	records[id] = rec
	if err := s.save(records); err != nil {
		return nil, err
	}
	return secret, nil
}

// admitPersistInterval throttles disk writes for repeated LastAdmittedAt
// updates of already-admitted hosts; a host's very first admission is always
// persisted immediately so it leaves the 24h unused-GC bucket across restarts.
const admitPersistInterval = time.Hour

// liveHostStore is the running relay server's synchronized view of enrolled
// hosts, backed by workspaces.json on disk when path is non-empty (or purely
// in memory for unit tests that construct Server without a DataDir).
type liveHostStore struct {
	mu            sync.Mutex
	backing       *hostStore // nil = in-memory only
	records       map[string]hostRecord
	lastPersisted map[string]time.Time
	dirty         bool
}

func newLiveHostStore(dir string) (*liveHostStore, error) {
	ls := &liveHostStore{
		records:       make(map[string]hostRecord),
		lastPersisted: make(map[string]time.Time),
	}
	if dir != "" {
		hs := newHostStore(dir)
		recs, err := hs.load()
		if err != nil {
			return nil, err
		}
		ls.backing = &hs
		ls.records = recs
	}
	return ls, nil
}

func newMemoryHostStore() *liveHostStore {
	return &liveHostStore{
		records:       make(map[string]hostRecord),
		lastPersisted: make(map[string]time.Time),
	}
}

// seed registers every stored host into v.
func (ls *liveHostStore) seed(v *admission.Verifier) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	for id, rec := range ls.records {
		v.Register(admission.Workspace{ID: id, SecretHash: rec.SecretHash})
	}
}

// add records a newly enrolled host (only its StoredKey hash and CreatedAt,
// never the raw secret) and persists atomically if backed by disk.
func (ls *liveHostStore) add(id string, secretHash []byte, now time.Time, maxHosts int) error {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if maxHosts > 0 && len(ls.records) >= maxHosts {
		return ErrHostCapReached
	}
	if _, exists := ls.records[id]; exists {
		return fmt.Errorf("relay host %q already enrolled", id)
	}
	rec := hostRecord{
		SecretHash: append([]byte(nil), secretHash...),
		CreatedAt:  now.UTC(),
	}
	ls.records[id] = rec
	if ls.backing != nil {
		if err := ls.backing.save(ls.records); err != nil {
			delete(ls.records, id)
			return err
		}
		ls.dirty = false
	}
	return nil
}

// touchAdmitted updates LastAdmittedAt for id. The first admission is flushed
// to disk immediately; subsequent updates are throttled to admitPersistInterval.
func (ls *liveHostStore) touchAdmitted(id string, now time.Time) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	rec, ok := ls.records[id]
	if !ok {
		return
	}
	firstAdmit := rec.LastAdmittedAt.IsZero()
	rec.LastAdmittedAt = now.UTC()
	ls.records[id] = rec
	if ls.backing == nil {
		return
	}
	if firstAdmit || now.Sub(ls.lastPersisted[id]) >= admitPersistInterval {
		if err := ls.backing.save(ls.records); err == nil {
			ls.lastPersisted[id] = now
			ls.dirty = false
		}
	} else {
		ls.dirty = true
	}
}

// gc deletes hosts that were never admitted within unusedTTL (when CreatedAt
// is recorded) or have been idle past idleTTL without an active session.
// Returns the deleted host ids so the caller can unregister them from the
// admission verifier.
func (ls *liveHostStore) gc(now time.Time, unusedTTL, idleTTL time.Duration, isActive func(id string) bool) []string {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	var removed []string
	for id, rec := range ls.records {
		if isActive != nil && isActive(id) {
			continue
		}
		if rec.LastAdmittedAt.IsZero() {
			if unusedTTL > 0 && !rec.CreatedAt.IsZero() && !now.Before(rec.CreatedAt.Add(unusedTTL)) {
				delete(ls.records, id)
				delete(ls.lastPersisted, id)
				removed = append(removed, id)
			}
			continue
		}
		if idleTTL > 0 && !now.Before(rec.LastAdmittedAt.Add(idleTTL)) {
			delete(ls.records, id)
			delete(ls.lastPersisted, id)
			removed = append(removed, id)
		}
	}
	if len(removed) > 0 && ls.backing != nil {
		if err := ls.backing.save(ls.records); err == nil {
			ls.dirty = false
		}
	}
	return removed
}

// count returns the number of enrolled hosts currently tracked.
func (ls *liveHostStore) count() int {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return len(ls.records)
}

// flush persists any throttled LastAdmittedAt updates to disk.
func (ls *liveHostStore) flush() {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if ls.dirty && ls.backing != nil {
		if err := ls.backing.save(ls.records); err == nil {
			ls.dirty = false
		}
	}
}
