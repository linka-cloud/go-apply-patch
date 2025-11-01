package applypatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wrapPatch(body string) string {
	var b strings.Builder
	b.WriteString(beginPatchMarker)
	b.WriteString("\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	b.WriteString(endPatchMarker)
	return b.String()
}

func TestParsePatchAddDeleteUpdate(t *testing.T) {
	patch := wrapPatch(strings.Join([]string{
		"*** Add File: path/add.py",
		"+abc",
		"+def",
		"*** Delete File: path/delete.py",
		"*** Update File: path/update.py",
		"*** Move to: path/update2.py",
		"@@ change_context",
		" context",
		"-remove",
		"+add",
	}, "\n"))

	args, err := Parse(patch)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(args) != 3 {
		t.Fatalf("expected 3 hunks, got %d", len(args))
	}

	add := args[0]
	if add.Type != HunkTypeAdd || add.Path != "path/add.py" || add.Contents != "abc\ndef\n" {
		t.Fatalf("unexpected add hunk: %+v", add)
	}

	del := args[1]
	if del.Type != HunkTypeDelete || del.Path != "path/delete.py" {
		t.Fatalf("unexpected delete hunk: %+v", del)
	}

	upd := args[2]
	if upd.Type != HunkTypeUpdate || upd.Path != "path/update.py" {
		t.Fatalf("unexpected update hunk: %+v", upd)
	}
	if upd.MovePath == nil || *upd.MovePath != "path/update2.py" {
		t.Fatalf("expected move path")
	}
	if len(upd.Chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(upd.Chunks))
	}
	chunk := upd.Chunks[0]
	if chunk.ChangeContext == nil || *chunk.ChangeContext != "change_context" {
		t.Fatalf("unexpected change context: %+v", chunk)
	}
	if len(chunk.OldLines) != 2 || chunk.OldLines[1] != "remove" {
		t.Fatalf("unexpected old lines: %+v", chunk.OldLines)
	}
	if len(chunk.NewLines) != 2 || chunk.NewLines[1] != "add" {
		t.Fatalf("unexpected new lines: %+v", chunk.NewLines)
	}
}

func TestMaybeParseDirect(t *testing.T) {
	patch := wrapPatch(strings.Join([]string{
		"*** Add File: foo",
		"+hi",
	}, "\n"))
	parsed, ok, err := MaybeParse(patch)
	if err != nil {
		t.Fatalf("maybe parse: %v", err)
	}
	if !ok || parsed == nil {
		t.Fatalf("expected body result")
	}
}

func TestMaybeParseDupplicatedEnd(t *testing.T) {
	patch := wrapPatch(strings.Join([]string{
		"*** Add File: foo",
		"+hi",
	}, "\n"))
	patch += "\n" + endPatchMarker + "\n"
	parsed, ok, err := MaybeParse(patch)
	if err != nil {
		t.Fatalf("maybe parse: %v", err)
	}
	if !ok || parsed == nil {
		t.Fatalf("expected body result")
	}
}

func TestParseRejectsAbsolutePath(t *testing.T) {
	patch := wrapPatch(strings.Join([]string{
		"*** Add File: /tmp/foo.txt",
		"+hi",
	}, "\n"))

	if _, err := Parse(patch); err == nil {
		t.Fatalf("expected error for absolute path")
	}
}

func TestParseRejectsAbsoluteMove(t *testing.T) {
	patch := wrapPatch(strings.Join([]string{
		"*** Update File: foo.txt",
		"*** Move to: /tmp/foo.txt",
		"@@",
		"-old",
		"+new",
	}, "\n"))

	if _, err := Parse(patch); err == nil {
		t.Fatalf("expected error for absolute move path")
	}
}

func TestMaybeParseVerified(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "foo.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0o666); err != nil {
		t.Fatalf("write: %v", err)
	}

	patch := wrapPatch(strings.Join([]string{
		"*** Update File: foo.txt",
		"@@",
		"-old",
		"+new",
	}, "\n"))

	action, ok, err := MaybeParseVerified(patch, dir)
	if err != nil {
		t.Fatalf("maybe parse verified: %v", err)
	}
	if !ok || action == nil {
		t.Fatalf("expected verified action")
	}
	if len(action.Changes) != 1 {
		t.Fatalf("expected one change, got %d", len(action.Changes))
	}
	for path := range action.Changes {
		if path != "foo.txt" {
			t.Fatalf("expected change for foo.txt, got %s", path)
		}
	}
}

func TestMaybeParseVerifiedRelativeWorkdir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rel := "sub/foo.txt"
	abs := filepath.Join(dir, rel)
	if err := os.WriteFile(abs, []byte("old\n"), 0o666); err != nil {
		t.Fatalf("write: %v", err)
	}

	patch := wrapPatch(strings.Join([]string{
		"*** Update File: " + rel,
		"@@",
		"-old",
		"+new",
	}, "\n"))

	action, ok, err := MaybeParseVerified(patch, dir)
	if err != nil {
		t.Fatalf("maybe parse verified: %v", err)
	}
	if !ok || action == nil {
		t.Fatalf("expected verified action")
	}
	if len(action.Changes) != 1 {
		t.Fatalf("expected one change, got %d", len(action.Changes))
	}
	for path := range action.Changes {
		if path != rel {
			t.Fatalf("expected change for %s, got %s", rel, path)
		}
	}
}

func TestMaybeParseVerifiedNotPatch(t *testing.T) {
	_, ok, err := MaybeParseVerified("", t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false for empty input")
	}
}

func TestApplyAddDeleteUpdate(t *testing.T) {
	dir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	addRel := "add.txt"
	delRel := "del.txt"
	updateRel := "update.txt"
	moveRel := "moved.txt"

	if err := os.WriteFile(filepath.Join(dir, delRel), []byte("x\n"), 0o666); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, updateRel), []byte("foo\nbar\n"), 0o666); err != nil {
		t.Fatalf("write: %v", err)
	}

	patch := wrapPatch(strings.Join([]string{
		"*** Add File: " + addRel,
		"+alpha",
		"*** Delete File: " + delRel,
		"*** Update File: " + updateRel,
		"*** Move to: " + moveRel,
		"@@",
		" foo",
		"-bar",
		"+baz",
	}, "\n"))

	affected, err := Apply(patch, dir)
	if err != nil {
		t.Fatalf("apply patch: %v", err)
	}
	if affected == nil {
		t.Fatalf("expected affected paths, got nil")
	}

	if data, err := os.ReadFile(filepath.Join(dir, addRel)); err != nil || string(data) != "alpha\n" {
		t.Fatalf("unexpected add file contents: %q err=%v", string(data), err)
	}

	if _, err := os.Stat(filepath.Join(dir, delRel)); !os.IsNotExist(err) {
		t.Fatalf("expected delete file to be removed, err=%v", err)
	}

	if data, err := os.ReadFile(filepath.Join(dir, moveRel)); err != nil || string(data) != "foo\nbaz\n" {
		t.Fatalf("unexpected move file contents: %q err=%v", string(data), err)
	}
}

func TestUnifiedDiffFromChunks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("foo\nbar\nbaz\nqux\n"), 0o666); err != nil {
		t.Fatalf("write: %v", err)
	}

	chunk1 := UpdateFileChunk{
		ChangeContext: strPtr("foo"),
		OldLines:      []string{"bar"},
		NewLines:      []string{"BAR"},
	}
	chunk2 := UpdateFileChunk{
		ChangeContext: strPtr("baz"),
		OldLines:      []string{"qux"},
		NewLines:      []string{"QUX"},
	}
	diff, err := unifiedDiffFromChunks(path, []UpdateFileChunk{chunk1, chunk2})
	if err != nil {
		t.Fatalf("unified diff: %v", err)
	}

	expected := strings.Join([]string{
		"@@ -1,4 +1,4 @@",
		" foo",
		"-bar",
		"+BAR",
		" baz",
		"-qux",
		"+QUX",
	}, "\n") + "\n"

	if diff.UnifiedDiff != expected {
		t.Fatalf("unexpected diff:\n%s\nexpected:\n%s", diff.UnifiedDiff, expected)
	}
}

func strPtr(s string) *string {
	return &s
}
