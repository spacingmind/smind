package fasttools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The multi-file edit (#1654, stage 3): fast_edit applies several exact
// replacements across files in the root as one change. Every path is
// resolved inside the root and passed to the edit check before anything is
// written; every replacement is applied in memory first, so a replacement
// that does not match leaves every file as it was. An optional verify (one
// check-runner command) runs after the write, and when it does not pass the
// files are restored.
const (
	// MaxEdits is the most replacements in one fast_edit call.
	MaxEdits = 20
	// MaxEditTextBytes caps the old and new text of one replacement.
	MaxEditTextBytes = 64 << 10
)

// ErrNoEditCheck refuses an edit when no edit check is set.
var ErrNoEditCheck = errors.New("no edit check is configured")

// Edit is one exact replacement. OldText must appear exactly once in the
// file, unless ReplaceAll, which replaces every occurrence (at least one).
// Several edits may name the same file; they apply in order.
type Edit struct {
	Path       string
	OldText    string
	NewText    string
	ReplaceAll bool
}

// EditedFile is one file a change wrote.
type EditedFile struct {
	Path         string `json:"path"`
	Replacements int    `json:"replacements"`
}

// EditResult is what one fast_edit call did. Applied is true only when every
// file was written and the verify (if any) passed; otherwise no file is left
// changed and Error says why (Restored says the files were written and then
// put back).
type EditResult struct {
	Applied  bool         `json:"applied"`
	Files    []EditedFile `json:"files,omitempty"`
	Verify   *CheckResult `json:"verify,omitempty"`
	Restored bool         `json:"restored,omitempty"`
	Error    string       `json:"error,omitempty"`
}

// SetEditCheck sets the check that decides whether a file may be written. It
// is called with the resolved absolute path of every file a call would
// change; an error refuses the whole call.
func (t *Tools) SetEditCheck(check func(abs string) error) { t.editCheck = check }

// editFile is one file's state while a call runs.
type editFile struct {
	abs     string
	rel     string
	mode    os.FileMode
	before  string
	after   string
	count   int
	written bool
}

// Edit applies edits as one change, then runs verify when it is set. It
// returns an error only for a call that is malformed as a whole; anything
// else is reported in the result.
func (t *Tools) Edit(ctx context.Context, edits []Edit, verify *CheckCommand) (EditResult, error) {
	if len(edits) == 0 {
		return EditResult{}, errors.New("fast_edit: no edits")
	}
	if len(edits) > MaxEdits {
		return EditResult{}, fmt.Errorf("fast_edit: at most %d edits per call", MaxEdits)
	}
	files, order, err := t.planEdits(edits)
	if err != nil {
		return EditResult{Error: err.Error()}, nil
	}
	if verify != nil {
		// Refuse a verify that cannot run before writing anything.
		if err := t.allowCommand(strings.TrimSpace(verify.Command)); err != nil {
			return EditResult{Error: "verify: " + err.Error()}, nil
		}
	}
	var res EditResult
	for _, key := range order {
		f := files[key]
		res.Files = append(res.Files, EditedFile{Path: f.rel, Replacements: f.count})
	}
	for _, key := range order {
		f := files[key]
		if err := os.WriteFile(f.abs, []byte(f.after), f.mode.Perm()); err != nil {
			f.written = true // a failed write may have truncated the file
			restoreErr := restoreEdits(files, order)
			res.Files = nil
			res.Error = fmt.Sprintf("write %s: %v", f.rel, err)
			res.Restored = true
			if restoreErr != nil {
				res.Error += "; " + restoreErr.Error()
			}
			return res, nil
		}
		f.written = true
	}
	if verify != nil {
		checks, err := t.Check(ctx, []CheckCommand{*verify}, false)
		if err != nil {
			res.Error = "verify: " + err.Error()
		} else {
			res.Verify = &checks[0]
			if checks[0].Status != CheckPassed {
				res.Error = "verify did not pass: " + checks[0].Status
			}
		}
		if res.Error != "" {
			res.Restored = true
			if err := restoreEdits(files, order); err != nil {
				res.Error += "; " + err.Error()
			}
			return res, nil
		}
	}
	res.Applied = true
	return res, nil
}

// planEdits resolves and checks every path and applies every replacement in
// memory. Any problem refuses the whole call before a file is written.
func (t *Tools) planEdits(edits []Edit) (map[string]*editFile, []string, error) {
	files := map[string]*editFile{}
	var order []string
	for i, e := range edits {
		if e.OldText == "" {
			return nil, nil, fmt.Errorf("edit %d: oldText is empty", i+1)
		}
		if len(e.OldText) > MaxEditTextBytes || len(e.NewText) > MaxEditTextBytes {
			return nil, nil, fmt.Errorf("edit %d: text longer than %d bytes", i+1, MaxEditTextBytes)
		}
		abs, err := t.resolveEdit(e.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("edit %d (%s): %w", i+1, e.Path, err)
		}
		f, ok := files[abs]
		if !ok {
			fi, err := os.Stat(abs)
			if err != nil {
				return nil, nil, fmt.Errorf("edit %d (%s): %w", i+1, e.Path, err)
			}
			if !fi.Mode().IsRegular() {
				return nil, nil, fmt.Errorf("edit %d (%s): not a regular file", i+1, e.Path)
			}
			if fi.Size() > MaxFileBytes {
				return nil, nil, fmt.Errorf("edit %d (%s): file larger than %d bytes", i+1, e.Path, MaxFileBytes)
			}
			raw, err := os.ReadFile(abs)
			if err != nil {
				return nil, nil, fmt.Errorf("edit %d (%s): %w", i+1, e.Path, err)
			}
			f = &editFile{abs: abs, rel: t.rel(abs), mode: fi.Mode(), before: string(raw), after: string(raw)}
			files[abs] = f
			order = append(order, abs)
		}
		n := strings.Count(f.after, e.OldText)
		switch {
		case n == 0:
			return nil, nil, fmt.Errorf("edit %d (%s): oldText not found", i+1, f.rel)
		case n > 1 && !e.ReplaceAll:
			return nil, nil, fmt.Errorf("edit %d (%s): oldText appears %d times; make it unique or set replaceAll", i+1, f.rel, n)
		}
		if e.ReplaceAll {
			f.after = strings.ReplaceAll(f.after, e.OldText, e.NewText)
		} else {
			f.after = strings.Replace(f.after, e.OldText, e.NewText, 1)
		}
		f.count += n
		if len(f.after) > MaxFileBytes {
			return nil, nil, fmt.Errorf("edit %d (%s): result larger than %d bytes", i+1, f.rel, MaxFileBytes)
		}
	}
	return files, order, nil
}

// resolveEdit is resolve for a file to be written: inside the root (also
// after symlinks), not under .git, and allowed by the edit check.
func (t *Tools) resolveEdit(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("path is empty")
	}
	var abs string
	if filepath.IsAbs(p) {
		abs = filepath.Clean(p)
	} else {
		abs = filepath.Join(t.root, filepath.FromSlash(p))
	}
	if !t.within(abs) {
		return "", ErrOutside
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	if !t.within(real) || real == t.root {
		return "", ErrOutside
	}
	for _, part := range strings.Split(t.rel(real), "/") {
		if part == ".git" {
			return "", errors.New("files under .git are not edited")
		}
	}
	if t.editCheck == nil {
		return "", ErrNoEditCheck
	}
	if err := t.editCheck(real); err != nil {
		return "", err
	}
	return real, nil
}

// restoreEdits puts every written file back to its content before the call.
func restoreEdits(files map[string]*editFile, order []string) error {
	var failed []string
	for _, key := range order {
		f := files[key]
		if !f.written {
			continue
		}
		if err := os.WriteFile(f.abs, []byte(f.before), f.mode.Perm()); err != nil {
			failed = append(failed, f.rel)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not restore %s", strings.Join(failed, ", "))
	}
	return nil
}
