package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// CompanyProfileFieldMaxBytes caps each field of the company profile, and
// CompanyProfileMaxBytes caps the fields together (#1573). The first prompt
// carries at most CompanyProfilePromptCap bytes of it.
const (
	CompanyProfileFieldMaxBytes = 4096
	CompanyProfileMaxBytes      = 8192
	CompanyProfilePromptCap     = 3072
)

// CompanyProfile is the Human's description of the company every agent works
// for (#1573): what it sells, who its customers are, how it speaks, what an
// agent must never do, and useful links. One per daemon. A new chat's first
// prompt carries it ahead of the workspace context; agents never write it
// (company.profile.set is human-only).
type CompanyProfile struct {
	Product   string `json:"product"`
	Customers string `json:"customers"`
	Voice     string `json:"voice"`
	NeverDo   string `json:"neverDo"`
	Links     string `json:"links"`
}

// Normalize trims every field and turns CRLF into LF.
func (p CompanyProfile) Normalize() CompanyProfile {
	clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	p.Product = clean(p.Product)
	p.Customers = clean(p.Customers)
	p.Voice = clean(p.Voice)
	p.NeverDo = clean(p.NeverDo)
	p.Links = clean(p.Links)
	return p
}

// Empty reports whether no field has text.
func (p CompanyProfile) Empty() bool {
	return p.Product == "" && p.Customers == "" && p.Voice == "" && p.NeverDo == "" && p.Links == ""
}

// Fields lists the profile's fields in prompt order with their labels.
func (p CompanyProfile) Fields() []CompanyProfileField {
	return []CompanyProfileField{
		{"product", "Product", p.Product},
		{"customers", "Customers", p.Customers},
		{"voice", "Voice", p.Voice},
		{"neverDo", "Never do", p.NeverDo},
		{"links", "Links", p.Links},
	}
}

// CompanyProfileField is one labeled field of a CompanyProfile.
type CompanyProfileField struct {
	Key   string
	Label string
	Value string
}

// ValidateCompanyProfile checks a normalized profile.
func ValidateCompanyProfile(p CompanyProfile) error {
	total := 0
	for _, f := range p.Fields() {
		if !utf8.ValidString(f.Value) {
			return fmt.Errorf("company profile %s must be valid UTF-8", f.Key)
		}
		if len(f.Value) > CompanyProfileFieldMaxBytes {
			return fmt.Errorf("company profile %s is %d bytes; the limit is %d", f.Key, len(f.Value), CompanyProfileFieldMaxBytes)
		}
		total += len(f.Value)
	}
	if total > CompanyProfileMaxBytes {
		return fmt.Errorf("company profile is %d bytes; the limit is %d", total, CompanyProfileMaxBytes)
	}
	return nil
}

// GetCompanyProfile returns the stored profile, or an empty one when the
// Human never saved one.
func (s *Store) GetCompanyProfile() (CompanyProfile, time.Time, error) {
	var raw string
	var at time.Time
	err := s.db.QueryRow(`SELECT profile, updated_at FROM company_profile WHERE id = 1`).Scan(&raw, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return CompanyProfile{}, time.Time{}, nil
	}
	if err != nil {
		return CompanyProfile{}, time.Time{}, fmt.Errorf("get company profile: %w", err)
	}
	var p CompanyProfile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return CompanyProfile{}, time.Time{}, fmt.Errorf("get company profile: decode: %w", err)
	}
	return p.Normalize(), at, nil
}

// SetCompanyProfile replaces the profile. An empty profile clears it.
func (s *Store) SetCompanyProfile(p CompanyProfile) (CompanyProfile, time.Time, error) {
	p = p.Normalize()
	if err := ValidateCompanyProfile(p); err != nil {
		return CompanyProfile{}, time.Time{}, err
	}
	now := time.Now().UTC()
	if p.Empty() {
		if _, err := s.db.Exec(`DELETE FROM company_profile WHERE id = 1`); err != nil {
			return CompanyProfile{}, time.Time{}, fmt.Errorf("clear company profile: %w", err)
		}
		return p, time.Time{}, nil
	}
	b, err := json.Marshal(p)
	if err != nil {
		return CompanyProfile{}, time.Time{}, fmt.Errorf("encode company profile: %w", err)
	}
	if _, err := s.db.Exec(`INSERT INTO company_profile (id, profile, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET profile = excluded.profile, updated_at = excluded.updated_at`, string(b), now); err != nil {
		return CompanyProfile{}, time.Time{}, fmt.Errorf("set company profile: %w", err)
	}
	return p, now, nil
}
