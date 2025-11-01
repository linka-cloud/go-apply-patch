package applypatch

import "errors"

var ErrParse = errors.New("apply_patch: parse error")

// Patch contains the raw patch payload and parsed hunks.
type Patch []Hunk

// HunkType identifies the type of change.
type HunkType int

const (
	HunkTypeAdd HunkType = iota
	HunkTypeDelete
	HunkTypeUpdate
)

// Hunk mirrors the Rust enum but uses a tagged struct.
type Hunk struct {
	Type     HunkType
	Path     string
	Contents string // used for add & delete (delete stores original content later)
	MovePath *string
	Chunks   []UpdateFileChunk
}

// UpdateFileChunk mirrors the Rust structure.
type UpdateFileChunk struct {
	ChangeContext *string
	OldLines      []string
	NewLines      []string
	EndOfFile     bool
}

// FileChangeType enumerates change variants.
type FileChangeType int

const (
	FileChangeAdd FileChangeType = iota
	FileChangeDelete
	FileChangeUpdate
)

// FileChange describes the change to a specific file.
type FileChange struct {
	Type        FileChangeType
	Content     string
	UnifiedDiff string
	MovePath    string
	NewContent  string
}

// Action contains per-file changes plus metadata.
type Action struct {
	Changes map[string]FileChange
	CWD     string
}

func (a *Action) IsEmpty() bool {
	return a == nil || len(a.Changes) == 0
}

// AffectedPaths AppliedPaths tracks filesystem modifications.
type AffectedPaths struct {
	Added    []string
	Modified []string
	Deleted  []string
}

// FileUpdate describes intended update results.
type FileUpdate struct {
	UnifiedDiff string
	Content     string
}

// Errors
var (
	ErrComputeReplacements = errors.New("applypatch: compute replacements failed")
)
