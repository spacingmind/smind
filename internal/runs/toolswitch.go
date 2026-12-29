package runs

// SetToolSwitch wires the optional tool sets (internal/toolsets): on reports
// whether the set with that id is on now.
func (reg *Registry) SetToolSwitch(on func(id string) bool) { reg.toolSwitch.Store(&on) }

// ToolOn reports whether an optional tool set is on. A registry nobody wired
// (a test, an embedded use) has every set on.
func (reg *Registry) ToolOn(id string) bool {
	if f := reg.toolSwitch.Load(); f != nil {
		return (*f)(id)
	}
	return true
}
