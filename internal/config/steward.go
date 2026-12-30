package config

import "fmt"

// StewardConfig is the steward section: the permission policy engine's switch
// (ADR-0047) and the cap of Steward Mode. Everything under it is a human edit
// of config.yaml only -- no RPC, agent or relay session can change it -- and
// the daemon reads the effective value on every decision (like
// plugins.enabled), so a change never needs a restart to take effect.
type StewardConfig struct {
	Policy StewardPolicyConfig `yaml:"policy"`
	// ModeMaxPerHour caps the asks the Steward answers per workspace per hour in
	// Steward Mode (#1334); over the cap an ask waits for the Human. 0 = 120.
	ModeMaxPerHour int `yaml:"modeMaxPerHour"`
}

// StewardPolicyConfig is the permission policy engine's switch (ADR-0047
// §2). Off by default: with no steward block the permission path is
// byte-for-byte today's. The switch being on says nothing about the policy
// file -- an invalid or unreadable file then means floor + ask, never
// allow-all -- and only a human edit turns it on.
type StewardPolicyConfig struct {
	Enabled bool `yaml:"enabled"`
}

// Validate refuses a negative cap; zero means the default.
func (c StewardConfig) Validate() error {
	if c.ModeMaxPerHour < 0 {
		return fmt.Errorf("steward.modeMaxPerHour must be >= 0, got %d", c.ModeMaxPerHour)
	}
	return nil
}
