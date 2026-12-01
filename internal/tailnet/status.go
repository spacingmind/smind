package tailnet

// Status is the wire representation of the daemon's dedicated tailnet listener.
// Optional address fields encode as null, rather than disappearing from JSON.
type Status struct {
	Enabled     bool    `json:"enabled"`
	State       string  `json:"state"`
	Address     *string `json:"address"`
	IP          *string `json:"ip"`
	Installed   bool    `json:"installed"`
	HasPassword bool    `json:"hasPassword"`
	Connections int     `json:"connections"`
	Locked      *string `json:"locked"`
}
