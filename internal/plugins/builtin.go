package plugins

import (
	"io/fs"
	"log/slog"
	"sort"

	pluginexamples "github.com/spacingmind/smind/plugin-examples"
)

// BuiltinSourcePrefix marks a built-in install source: `builtin:<name>`.
const BuiltinSourcePrefix = "builtin:"

// BuiltinNames lists the built-in plugins embedded in this binary, by the
// name `builtin:<name>` installs.
func BuiltinNames() []string { return pluginexamples.Names() }

// copyFS copies an embedded directory into dest (an existing empty
// directory) under the same rules as CopyDir: the same name and size checks,
// the same limits, the same tree hash (file modes are not part of it, and
// embedded files carry no modes, so a builtin install hashes the same as a
// directory install of the same content).
func copyFS(fsys fs.FS, dest string, lim Limits) (string, error) {
	w := newTreeWriter(dest, lim)
	w.hasher = &treeHasher{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			if _, err := CleanEntryName(p); err != nil {
				return err
			}
			return w.mkdir(p)
		}
		if !d.Type().IsRegular() {
			return newErr(CodeUnsafeEntry, "entry %q is not a regular file", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f, err := fsys.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return w.writeFile(p, f, false, info.Size())
	})
	if err != nil {
		return "", err
	}
	return w.hasher.sum(), nil
}

// BuiltinInfo is one embedded plugin as plugin.builtins reports it: what the
// Recommended card shows before anything is installed.
type BuiltinInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// Counts of what the manifest declares it adds.
	Skills   int `json:"skills"`
	Commands int `json:"commands"`
	Profiles int `json:"profiles"`
}

// Builtins lists the plugins embedded in this binary with what they declare,
// for the Recommended card and `smind plugin install builtin:<name>`. The
// list is computed once: embedded files cannot change while the daemon runs.
// An install still runs every check; a pack that fails them is listed here
// (its counts come from its manifest) and refuses at stage time.
func (m *Manager) Builtins() []BuiltinInfo {
	m.builtinOnce.Do(func() {
		var out []BuiltinInfo
		for _, name := range BuiltinNames() {
			sub, err := pluginexamples.Sub(name)
			if err != nil {
				slog.Warn("plugins: embedded pack is unreadable", "plugin", name, "err", err)
				continue
			}
			raw, err := fs.ReadFile(sub, ManifestFile)
			if err != nil {
				slog.Warn("plugins: embedded pack has no manifest", "plugin", name, "err", err)
				continue
			}
			man, err := parseManifest(raw, m.version, true)
			if err != nil {
				slog.Warn("plugins: embedded pack manifest is invalid", "plugin", name, "err", err)
				continue
			}
			out = append(out, BuiltinInfo{
				ID: man.ID, Name: man.Name, Version: man.Version, Description: man.Description,
				Skills:   len(man.Contributes.Skills),
				Commands: len(man.Contributes.Commands),
				Profiles: len(man.Contributes.Profiles),
			})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		m.builtins = out
	})
	return m.builtins
}
