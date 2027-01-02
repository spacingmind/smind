package config

// ToolsConfig turns the optional tool sets on (internal/toolsets). Every set is
// off by default; `smind tools` lists them.
type ToolsConfig struct {
	Validation  bool `yaml:"validation"`
	BuilderGate bool `yaml:"builderGate"`
	AutoEnqueue bool `yaml:"autoEnqueue"`
	Handoffs    bool `yaml:"handoffs"`
	Goals       bool `yaml:"goals"`
	Supervision bool `yaml:"supervision"`
	Memory      bool `yaml:"memory"`
	Knowledge   bool `yaml:"knowledge"`
	TreeChannel bool `yaml:"treeChannel"`
	SeatRules   bool `yaml:"seatRules"`
	Dictation   bool `yaml:"dictation"`

	// These lift a protection.
	FullAuto     bool `yaml:"fullAuto"`
	AnyWorkspace bool `yaml:"anyWorkspace"`
	AutoContinue bool `yaml:"autoContinue"`

	PermissionAnswers bool `yaml:"permissionAnswers"`
	Workspaces        bool `yaml:"workspaces"`
	Terminals         bool `yaml:"terminals"`
}
