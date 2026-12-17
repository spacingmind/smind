// Package pluginexamples holds the example plugins checked into the
// repository. The engineering pack is embedded in the daemon binary, so
// `smind plugin install builtin:engineering` works with no network and no
// repository checkout (issue #1473), and so are the support pack (#1585) and
// the growth pack (#1586); the other folders are authoring examples installed
// from a checkout.
package pluginexamples

import (
	"embed"
	"io/fs"
	"sort"
)

// embedded holds every built-in plugin. Each top-level directory is one
// plugin, named by its folder (and by the id its manifest declares).
//
//go:embed engineering growth support
var embedded embed.FS

// Sub returns the embedded directory of one built-in plugin by name.
func Sub(name string) (fs.FS, error) {
	return fs.Sub(embedded, name)
}

// Names lists the built-in plugins embedded in this binary, sorted.
func Names() []string {
	ents, err := embedded.ReadDir(".")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}
