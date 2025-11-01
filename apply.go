package applypatch

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed instructions.md
var Instructions string

const Name = "apply_patch"

// MaybeParse attempts to parse the provided patch text.
func MaybeParse(patch string) (Patch, bool, error) {
	if strings.TrimSpace(patch) == "" {
		return nil, false, nil
	}
	p, err := Parse(patch)
	if err != nil {
		return nil, false, err
	}
	return p, true, nil
}

// MaybeParseVerified adds filesystem verification.
func MaybeParseVerified(patch string, cwd string) (*Action, bool, error) {
	p, ok, err := MaybeParse(patch)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}

	action, err := verify(p, cwd)
	if err != nil {
		return nil, false, err
	}
	return action, true, nil
}

func verify(patch Patch, cwd string) (*Action, error) {
	changes := make(map[string]FileChange)
	for _, hunk := range patch {
		absPath := resolvePath(cwd, hunk.Path)
		displayPath := toDisplayPath(cwd, absPath)
		switch hunk.Type {
		case HunkTypeAdd:
			changes[displayPath] = FileChange{
				Type:    FileChangeAdd,
				Content: hunk.Contents,
			}
		case HunkTypeDelete:
			content, err := os.ReadFile(absPath)
			if err != nil {
				return nil, fmt.Errorf("applypatch: read %s: %w", absPath, err)
			}
			changes[displayPath] = FileChange{
				Type:    FileChangeDelete,
				Content: string(content),
			}
		case HunkTypeUpdate:
			update, err := unifiedDiffFromChunks(absPath, hunk.Chunks)
			if err != nil {
				return nil, err
			}
			var moveDisplay string
			if hunk.MovePath != nil {
				moveAbs := resolvePath(cwd, *hunk.MovePath)
				moveDisplay = toDisplayPath(cwd, moveAbs)
			}
			changes[displayPath] = FileChange{
				Type:        FileChangeUpdate,
				UnifiedDiff: update.UnifiedDiff,
				MovePath:    moveDisplay,
				NewContent:  update.Content,
			}
		}
	}

	action := &Action{
		Changes: changes,
		CWD:     cwd,
	}
	return action, nil
}

func resolvePath(base, path string) string {
	clean := filepath.Clean(path)
	if filepath.IsAbs(clean) {
		return clean
	}
	if base == "" {
		return clean
	}
	return filepath.Join(base, clean)
}

func toDisplayPath(base, path string) string {
	clean := filepath.Clean(path)
	if filepath.IsAbs(clean) && base != "" {
		if rel, err := filepath.Rel(base, clean); err == nil {
			clean = rel
		}
	}
	return filepath.ToSlash(clean)
}

// Apply parses and applies the patch, returning affected paths.
func Apply(patch string, cwd string) (*AffectedPaths, error) {
	p, err := Parse(patch)
	if err != nil {
		return nil, err
	}
	return ApplyPatch(p, cwd)
}

// ApplyPatch applies parsed hunks to the filesystem.
func ApplyPatch(patch Patch, cwd string) (*AffectedPaths, error) {
	affected, err := applyHunksToFiles(patch, cwd)
	if err != nil {
		return nil, err
	}
	return affected, nil
}

func applyHunksToFiles(hunks []Hunk, cwd string) (*AffectedPaths, error) {
	if len(hunks) == 0 {
		return nil, fmt.Errorf("applypatch: no files were modified")
	}
	affected := &AffectedPaths{}
	for _, hunk := range hunks {
		switch hunk.Type {
		case HunkTypeAdd:
			absPath := resolvePath(cwd, hunk.Path)
			if err := ensureParentDir(absPath); err != nil {
				return nil, err
			}
			if err := os.WriteFile(absPath, []byte(hunk.Contents), 0o666); err != nil {
				return nil, fmt.Errorf("applypatch: write %s: %w", absPath, err)
			}
			affected.Added = append(affected.Added, hunk.Path)
		case HunkTypeDelete:
			absPath := resolvePath(cwd, hunk.Path)
			if err := os.Remove(absPath); err != nil {
				return nil, fmt.Errorf("applypatch: delete %s: %w", absPath, err)
			}
			affected.Deleted = append(affected.Deleted, hunk.Path)
		case HunkTypeUpdate:
			srcAbs := resolvePath(cwd, hunk.Path)
			applied, err := deriveNewContentsFromChunks(srcAbs, hunk.Chunks)
			if err != nil {
				return nil, err
			}
			if hunk.MovePath != nil && *hunk.MovePath != "" {
				destAbs := resolvePath(cwd, *hunk.MovePath)
				if err := ensureParentDir(destAbs); err != nil {
					return nil, err
				}
				if err := os.WriteFile(destAbs, []byte(applied.NewContents), 0o666); err != nil {
					return nil, fmt.Errorf("applypatch: write %s: %w", destAbs, err)
				}
				if err := os.Remove(srcAbs); err != nil {
					return nil, fmt.Errorf("applypatch: remove %s: %w", srcAbs, err)
				}
				affected.Modified = append(affected.Modified, toDisplayPath(cwd, destAbs))
			} else {
				if err := os.WriteFile(srcAbs, []byte(applied.NewContents), 0o666); err != nil {
					return nil, fmt.Errorf("applypatch: write %s: %w", srcAbs, err)
				}
				affected.Modified = append(affected.Modified, hunk.Path)
			}
		}
	}
	return affected, nil
}

// PrintSummary renders a git-style summary of affected paths.
func PrintSummary(affected *AffectedPaths) string {
	if affected == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Success. Updated the following files:\n")
	for _, path := range affected.Added {
		b.WriteString(fmt.Sprintf("A %s\n", path))
	}
	for _, path := range affected.Modified {
		b.WriteString(fmt.Sprintf("M %s\n", path))
	}
	for _, path := range affected.Deleted {
		b.WriteString(fmt.Sprintf("D %s\n", path))
	}
	return b.String()
}

func ensureParentDir(path string) error {
	parent := filepath.Dir(path)
	if parent == "." || parent == "" {
		return nil
	}
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return fmt.Errorf("applypatch: create parent directories for %s: %w", path, err)
	}
	return nil
}

type appliedPatch struct {
	OriginalContents string
	NewContents      string
}

func deriveNewContentsFromChunks(path string, chunks []UpdateFileChunk) (*appliedPatch, error) {
	originalBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("applypatch: read %s: %w", path, err)
	}
	originalContents := string(originalBytes)
	originalLines := strings.Split(originalContents, "\n")
	if len(originalLines) > 0 && originalLines[len(originalLines)-1] == "" {
		originalLines = originalLines[:len(originalLines)-1]
	}
	replacements, err := computeReplacements(originalLines, path, chunks)
	if err != nil {
		return nil, err
	}
	newLines := applyReplacements(originalLines, replacements)
	if len(newLines) == 0 || newLines[len(newLines)-1] != "" {
		newLines = append(newLines, "")
	}
	newContents := strings.Join(newLines, "\n")
	return &appliedPatch{
		OriginalContents: originalContents,
		NewContents:      newContents,
	}, nil
}

type replacement struct {
	Start   int
	OldLen  int
	NewText []string
}

func computeReplacements(originalLines []string, path string, chunks []UpdateFileChunk) ([]replacement, error) {
	var replacements []replacement
	lineIndex := 0

	for _, chunk := range chunks {
		if chunk.ChangeContext != nil {
			if idx, ok := seekSequence(originalLines, []string{*chunk.ChangeContext}, lineIndex, false); ok {
				lineIndex = idx + 1
			} else {
				return nil, fmt.Errorf("%w: failed to find context %q in %s", ErrComputeReplacements, *chunk.ChangeContext, path)
			}
		}

		if len(chunk.OldLines) == 0 {
			insertionIdx := len(originalLines)
			if len(originalLines) > 0 && originalLines[len(originalLines)-1] == "" {
				insertionIdx--
			}
			replacements = append(replacements, replacement{
				Start:   insertionIdx,
				OldLen:  0,
				NewText: cloneStringSlice(chunk.NewLines),
			})
			continue
		}

		pattern := cloneStringSlice(chunk.OldLines)
		newSlice := cloneStringSlice(chunk.NewLines)

		startIdx, ok := seekSequence(originalLines, pattern, lineIndex, chunk.EndOfFile)
		if !ok && len(pattern) > 0 && pattern[len(pattern)-1] == "" {
			pattern = pattern[:len(pattern)-1]
			if len(newSlice) > 0 && newSlice[len(newSlice)-1] == "" {
				newSlice = newSlice[:len(newSlice)-1]
			}
			startIdx, ok = seekSequence(originalLines, pattern, lineIndex, chunk.EndOfFile)
		}
		if !ok {
			return nil, fmt.Errorf("%w: failed to find expected lines in %s:\n%s", ErrComputeReplacements, path, strings.Join(chunk.OldLines, "\n"))
		}
		replacements = append(replacements, replacement{
			Start:   startIdx,
			OldLen:  len(pattern),
			NewText: newSlice,
		})
		lineIndex = startIdx + len(pattern)
	}

	sort.Slice(replacements, func(i, j int) bool {
		return replacements[i].Start < replacements[j].Start
	})
	return replacements, nil
}

func cloneStringSlice(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func applyReplacements(lines []string, replacements []replacement) []string {
	result := cloneStringSlice(lines)
	sort.Slice(replacements, func(i, j int) bool {
		return replacements[i].Start > replacements[j].Start
	})
	for _, rep := range replacements {
		start := rep.Start
		if start < 0 {
			start = 0
		}
		if start > len(result) {
			start = len(result)
		}
		end := start + rep.OldLen
		if end > len(result) {
			end = len(result)
		}
		newSegment := cloneStringSlice(rep.NewText)
		result = append(result[:start], append(newSegment, result[end:]...)...)
	}
	return result
}

// UnifiedDiffFromChunks mirrors the Rust helper (context radius 1).
func unifiedDiffFromChunks(path string, chunks []UpdateFileChunk) (*FileUpdate, error) {
	return unifiedDiffFromChunksWithContext(path, chunks, 1)
}

func unifiedDiffFromChunksWithContext(path string, chunks []UpdateFileChunk, context int) (*FileUpdate, error) {
	applied, err := deriveNewContentsFromChunks(path, chunks)
	if err != nil {
		return nil, err
	}
	unified := buildUnifiedDiff(applied.OriginalContents, applied.NewContents, context)
	return &FileUpdate{
		UnifiedDiff: unified,
		Content:     applied.NewContents,
	}, nil
}
