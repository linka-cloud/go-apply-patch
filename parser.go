package applypatch

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	beginPatchMarker         = "*** Begin Patch"
	endPatchMarker           = "*** End Patch"
	addFileMarker            = "*** Add File: "
	deleteFileMarker         = "*** Delete File: "
	updateFileMarker         = "*** Update File: "
	moveToMarker             = "*** Move to: "
	eofMarker                = "*** End of File"
	changeContextMarker      = "@@ "
	emptyChangeContextMarker = "@@"
)

// Parse parses the given patch text into a Patch.
func Parse(patch string) (Patch, error) {
	return parsePatchText(patch)
}

func parsePatchText(patch string) (Patch, error) {
	trimmed := strings.TrimSpace(patch)
	lines := strings.Split(trimmed, "\n")
	if err := checkPatchBoundaries(lines); err != nil {
		return nil, err
	}
	if len(lines) <= 2 {
		return nil, nil
	}
	body := lines[1 : len(lines)-1]
	var hunks []Hunk
	lineNumber := 2
	for len(body) > 0 {
		hunk, consumed, err := parseOneHunk(body, lineNumber)
		if err != nil {
			return nil, err
		}
		if hunk != nil {
			hunks = append(hunks, *hunk)
		}
		body = body[consumed:]
		lineNumber += consumed
	}
	return hunks, nil
}

func checkPatchBoundaries(lines []string) error {
	if len(lines) == 0 {
		return parseError(0, "the first line of the patch must be '%s'", beginPatchMarker)
	}
	first := lines[0]
	last := lines[len(lines)-1]
	if first != beginPatchMarker {
		return parseError(1, "the first line of the patch must be '%s'", beginPatchMarker)
	}
	if last != endPatchMarker {
		return parseError(len(lines), "the last line of the patch must be '%s'", endPatchMarker)
	}
	return nil
}

func parseOneHunk(lines []string, lineNumber int) (*Hunk, int, error) {
	if len(lines) == 0 {
		return nil, 0, parseError(lineNumber, "unexpected end of patch")
	}
	header := strings.TrimSpace(lines[0])
	if rawPath, ok := strings.CutPrefix(header, addFileMarker); ok {
		path, err := normalizePatchPath(rawPath, lineNumber, "Add File")
		if err != nil {
			return nil, 0, err
		}
		content, consumed := parseAddHunk(lines[1:])
		return &Hunk{
			Type:     HunkTypeAdd,
			Path:     path,
			Contents: content,
		}, consumed + 1, nil
	}
	if rawPath, ok := strings.CutPrefix(header, deleteFileMarker); ok {
		path, err := normalizePatchPath(rawPath, lineNumber, "Delete File")
		if err != nil {
			return nil, 0, err
		}
		return &Hunk{
			Type: HunkTypeDelete,
			Path: path,
		}, 1, nil
	}
	if rawPath, ok := strings.CutPrefix(header, updateFileMarker); ok {
		path, err := normalizePatchPath(rawPath, lineNumber, "Update File")
		if err != nil {
			return nil, 0, err
		}
		return parseUpdateHunk(path, lines[1:], lineNumber+1)
	}
	// tolerate extra patch end marker
	if _, ok := strings.CutPrefix(header, endPatchMarker); ok {
		return nil, 1, nil
	}
	return nil, 0, parseError(lineNumber, "'%s' is not a valid hunk header. Valid hunk headers: '*** Add File: {path}', '*** Delete File: {path}', '*** Update File: {path}'", header)
}

func parseAddHunk(lines []string) (string, int) {
	var builder strings.Builder
	consumed := 0
	for _, line := range lines {
		if !strings.HasPrefix(line, "+") {
			break
		}
		builder.WriteString(line[1:])
		builder.WriteString("\n")
		consumed++
	}
	return builder.String(), consumed
}

func parseUpdateHunk(path string, lines []string, lineNumber int) (*Hunk, int, error) {
	remaining := lines
	consumed := 1 // count header line already consumed in caller

	var movePath *string
	if len(remaining) > 0 {
		if candidate, ok := strings.CutPrefix(strings.TrimSpace(remaining[0]), moveToMarker); ok {
			normalized, err := normalizePatchPath(candidate, lineNumber, "Move to")
			if err != nil {
				return nil, 0, err
			}
			tmp := normalized
			movePath = &tmp
			remaining = remaining[1:]
			consumed++
			lineNumber++
		}
	}

	var chunks []UpdateFileChunk
	firstChunk := true
	for len(remaining) > 0 {
		if strings.TrimSpace(remaining[0]) == "" {
			remaining = remaining[1:]
			consumed++
			continue
		}
		if strings.HasPrefix(remaining[0], "***") {
			break
		}
		chunk, parsedLines, err := parseUpdateFileChunk(remaining, lineNumber+consumed-1, firstChunk)
		if err != nil {
			return nil, 0, err
		}
		chunks = append(chunks, *chunk)
		remaining = remaining[parsedLines:]
		consumed += parsedLines
		firstChunk = false
	}

	if len(chunks) == 0 {
		return nil, 0, parseError(lineNumber-1, "update file hunk for path '%s' is empty", path)
	}

	return &Hunk{
		Type:     HunkTypeUpdate,
		Path:     path,
		MovePath: movePath,
		Chunks:   chunks,
	}, consumed, nil
}

func parseUpdateFileChunk(lines []string, lineNumber int, allowMissingContext bool) (*UpdateFileChunk, int, error) {
	if len(lines) == 0 {
		return nil, 0, parseError(lineNumber, "update hunk does not contain any lines")
	}

	var changeContext *string
	start := 0
	switch {
	case lines[0] == emptyChangeContextMarker:
		start = 1
	case strings.HasPrefix(lines[0], changeContextMarker):
		content := strings.TrimPrefix(lines[0], changeContextMarker)
		changeContext = &content
		start = 1
	default:
		if !allowMissingContext {
			return nil, 0, parseError(lineNumber, "expected update hunk to start with a @@ context marker, got: '%s'", lines[0])
		}
	}

	if start >= len(lines) {
		return nil, 0, parseError(lineNumber+1, "update hunk does not contain any lines")
	}

	chunk := &UpdateFileChunk{
		ChangeContext: changeContext,
	}

	parsed := 0
	for _, line := range lines[start:] {
		if line == eofMarker {
			if parsed == 0 {
				return nil, 0, parseError(lineNumber+1, "update hunk does not contain any lines")
			}
			chunk.EndOfFile = true
			parsed++
			break
		}
		if line == "" {
			chunk.OldLines = append(chunk.OldLines, "")
			chunk.NewLines = append(chunk.NewLines, "")
			parsed++
			continue
		}
		switch line[0] {
		case ' ':
			content := line[1:]
			chunk.OldLines = append(chunk.OldLines, content)
			chunk.NewLines = append(chunk.NewLines, content)
		case '+':
			chunk.NewLines = append(chunk.NewLines, line[1:])
		case '-':
			chunk.OldLines = append(chunk.OldLines, line[1:])
		default:
			if parsed == 0 {
				return nil, 0, parseError(lineNumber+1, "unexpected line found in update hunk: '%s'. Every line should start with ' ' (context line), '+' (added line), or '-' (removed line)", line)
			}
			goto done
		}
		parsed++
	}

done:
	return chunk, parsed + start, nil
}

func normalizePatchPath(raw string, lineNumber int, context string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", parseError(lineNumber, "%s path must not be empty", context)
	}
	clean := filepath.Clean(trimmed)
	if filepath.IsAbs(clean) {
		return "", parseError(lineNumber, "%s path must be relative: %s", context, trimmed)
	}
	slash := filepath.ToSlash(clean)
	if slash == ".." || strings.HasPrefix(slash, "../") || strings.Contains(slash, "/../") || strings.HasSuffix(slash, "/..") {
		return "", parseError(lineNumber, "%s path must not escape the working directory: %s", context, trimmed)
	}
	if clean == "." {
		return "", parseError(lineNumber, "%s path must not be '.'", context)
	}
	return clean, nil
}

func parseError(line int, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if line > 0 {
		return fmt.Errorf("%w: line %d: %s", ErrParse, line, msg)
	}
	return fmt.Errorf("%w: %s", ErrParse, msg)
}
