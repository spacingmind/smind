package server

// bans.go — operator ban list for client IPs/CIDRs and relay host ids,
// persisted as bans.json alongside workspaces.json in the relay's data dir.
// Banned hosts behave identically to unknown hosts on admission (no oracle),
// and banning a live host disconnects its active streams immediately.

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/spacingmind/smind/internal/securefile"
)

const banFileName = "bans.json"

type banFile struct {
	IPs   []string `json:"ips,omitempty"`
	Hosts []string `json:"hosts,omitempty"`
}

// banList holds the active IP/CIDR and host bans with optional on-disk
// persistence.
type banList struct {
	mu       sync.RWMutex
	path     string // empty = in-memory only
	prefixes map[netip.Prefix]struct{}
	hosts    map[string]struct{}
}

func newBanList(dir string) (*banList, error) {
	b := &banList{
		prefixes: make(map[netip.Prefix]struct{}),
		hosts:    make(map[string]struct{}),
	}
	if dir == "" {
		return b, nil
	}
	b.path = filepath.Join(dir, banFileName)
	data, err := os.ReadFile(b.path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("relay ban list: read: %w", err)
	}
	var bf banFile
	if err := json.Unmarshal(data, &bf); err != nil {
		return nil, fmt.Errorf("relay ban list: parse %s: %w", b.path, err)
	}
	for _, raw := range bf.IPs {
		p, err := parseIPOrPrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("relay ban list: invalid ip %q: %w", raw, err)
		}
		b.prefixes[p] = struct{}{}
	}
	for _, h := range bf.Hosts {
		if h = strings.TrimSpace(h); h != "" {
			b.hosts[h] = struct{}{}
		}
	}
	return b, nil
}

// parseIPOrPrefix parses either a bare IP address (normalized to /32 or /128,
// unmapping IPv4-in-IPv6) or a CIDR prefix (masked to canonical network form).
func parseIPOrPrefix(raw string) (netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Prefix{}, fmt.Errorf("empty IP or CIDR")
	}
	if strings.Contains(raw, "/") {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return netip.Prefix{}, err
		}
		addr := p.Addr().Unmap()
		bits := p.Bits()
		if p.Addr().Is4In6() && bits >= 96 {
			bits -= 96
		}
		return netip.PrefixFrom(addr, bits).Masked(), nil
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

func (b *banList) saveLocked() error {
	if b.path == "" {
		return nil
	}
	bf := banFile{
		IPs:   make([]string, 0, len(b.prefixes)),
		Hosts: make([]string, 0, len(b.hosts)),
	}
	for p := range b.prefixes {
		bf.IPs = append(bf.IPs, p.String())
	}
	for h := range b.hosts {
		bf.Hosts = append(bf.Hosts, h)
	}
	sort.Strings(bf.IPs)
	sort.Strings(bf.Hosts)
	data, err := json.MarshalIndent(bf, "", "  ")
	if err != nil {
		return fmt.Errorf("relay ban list: marshal: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return fmt.Errorf("relay ban list: mkdir: %w", err)
	}
	tmp := b.path + ".tmp"
	if err := securefile.WriteFile(tmp, data); err != nil {
		return fmt.Errorf("relay ban list: write: %w", err)
	}
	if err := os.Rename(tmp, b.path); err != nil {
		return fmt.Errorf("relay ban list: rename: %w", err)
	}
	return nil
}

func (b *banList) banIP(raw string) error {
	p, err := parseIPOrPrefix(raw)
	if err != nil {
		return fmt.Errorf("invalid IP or CIDR %q: %w", raw, err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prefixes[p] = struct{}{}
	return b.saveLocked()
}

func (b *banList) unbanIP(raw string) error {
	p, err := parseIPOrPrefix(raw)
	if err != nil {
		return fmt.Errorf("invalid IP or CIDR %q: %w", raw, err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.prefixes[p]; !ok {
		return fmt.Errorf("IP %q is not banned", p.String())
	}
	delete(b.prefixes, p)
	return b.saveLocked()
}

func (b *banList) banHost(hostID string) error {
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return fmt.Errorf("empty host id")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hosts[hostID] = struct{}{}
	return b.saveLocked()
}

func (b *banList) unbanHost(hostID string) error {
	hostID = strings.TrimSpace(hostID)
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.hosts[hostID]; !ok {
		return fmt.Errorf("host %q is not banned", hostID)
	}
	delete(b.hosts, hostID)
	return b.saveLocked()
}

func (b *banList) isIPBanned(addr netip.Addr) bool {
	if b == nil || !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	b.mu.RLock()
	defer b.mu.RUnlock()
	for p := range b.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (b *banList) isHostBanned(hostID string) bool {
	if b == nil || hostID == "" {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	_, banned := b.hosts[hostID]
	return banned
}

func (b *banList) list() (ips []string, hosts []string) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	ips = make([]string, 0, len(b.prefixes))
	for p := range b.prefixes {
		ips = append(ips, p.String())
	}
	hosts = make([]string, 0, len(b.hosts))
	for h := range b.hosts {
		hosts = append(hosts, h)
	}
	sort.Strings(ips)
	sort.Strings(hosts)
	return ips, hosts
}

// BanIP adds an IP address or CIDR prefix to dataDir's persisted ban list.
func BanIP(dataDir, entry string) error {
	bl, err := newBanList(dataDir)
	if err != nil {
		return err
	}
	return bl.banIP(entry)
}

// UnbanIP removes an IP address or CIDR prefix from dataDir's ban list.
func UnbanIP(dataDir, entry string) error {
	bl, err := newBanList(dataDir)
	if err != nil {
		return err
	}
	return bl.unbanIP(entry)
}

// BanHost adds a relay host id to dataDir's persisted ban list.
func BanHost(dataDir, hostID string) error {
	bl, err := newBanList(dataDir)
	if err != nil {
		return err
	}
	return bl.banHost(hostID)
}

// UnbanHost removes a relay host id from dataDir's ban list.
func UnbanHost(dataDir, hostID string) error {
	bl, err := newBanList(dataDir)
	if err != nil {
		return err
	}
	return bl.unbanHost(hostID)
}

// ListBans returns the sorted banned IP/CIDRs and host ids in dataDir.
func ListBans(dataDir string) (ips []string, hosts []string, err error) {
	bl, err := newBanList(dataDir)
	if err != nil {
		return nil, nil, err
	}
	ips, hosts = bl.list()
	return ips, hosts, nil
}
