package permpolicy

import "strconv"

// ownScratchDir is the run's own per-task scratch dir under the install
// state: SMIND_HOME/scratch/<task id>. The id is the run's own
// (Request.TaskID, from the run context), never a path the agent named, and
// it is written in its canonical decimal form, so a sibling task ("8" vs
// "7"), a longer id sharing the prefix ("70") or a ".." segment can never
// match it. "" means the request identifies no task or no daemon home, and
// then nothing is exempt: the floor stays deny.
func ownScratchDir(req Request) string {
	if req.TaskID <= 0 || req.SmindHome == "" {
		return ""
	}
	return req.pl().join(req.SmindHome, "scratch", strconv.FormatInt(req.TaskID, 10))
}

// ownScratchRoot is ownScratchDir, resolved, and only when the scratch and
// task components are real: the daemon home may itself sit behind a symlink
// (a temp dir on macOS), but a `scratch` or task dir replaced by a link would
// widen the exemption to wherever it points, so that case is refused ("").
func ownScratchRoot(req Request) string {
	dir := ownScratchDir(req)
	if dir == "" {
		return ""
	}
	pl := req.pl()
	home, err := pl.resolve(req.SmindHome, "")
	if err != nil {
		return ""
	}
	want := pl.join(home, "scratch", strconv.FormatInt(req.TaskID, 10))
	got, err := pl.resolve(dir, "")
	if err != nil || !pl.eq(got, want) {
		return ""
	}
	return got
}

// inOwnScratch reports whether a resolved path is the run's own scratch dir or
// lies under it. resolved must already be resolved (resolveFloor and
// SegmentPaths do): a link inside the scratch dir that points into the install
// state resolves to its target and is therefore not in it.
func inOwnScratch(req Request, resolved string) bool {
	root := ownScratchRoot(req)
	return root != "" && req.pl().under(resolved, root)
}

// ownScratchReason names the floor exemption in a decision's reasons, so the
// audit tells an own-scratch allow apart from a generic ask and from an
// install-state deny ("floor no-install-state: ..."). paths are the resolved
// paths the decision was based on.
func ownScratchReason(req Request, paths []string) string {
	for _, p := range paths {
		if inOwnScratch(req, p) {
			return "own scratch dir " + ownScratchDir(req) + ": allowed by the floor"
		}
	}
	return ""
}

// withOwnScratchReason adds ownScratchReason to a decision's reasons (the
// audit row keeps them joined). A floor deny returns before this, so a denied
// request never carries the exemption note.
func withOwnScratchReason(req Request, d Decision) Decision {
	if note := ownScratchReason(req, d.Paths); note != "" {
		d.Reasons = append(d.Reasons, note)
	}
	return d
}
