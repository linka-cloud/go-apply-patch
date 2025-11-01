package applypatch

import (
	"fmt"
	"strings"
)

type diffType int

const (
	diffEqual diffType = iota
	diffInsert
	diffDelete
)

type diffOp struct {
	typ   diffType
	lines []string
}

func buildUnifiedDiff(oldText, newText string, context int) string {
	oldLines := splitLinesForDiff(oldText)
	newLines := splitLinesForDiff(newText)
	ops := diffSequence(oldLines, newLines)
	if len(ops) == 0 {
		return ""
	}
	if len(ops) == 1 && ops[0].typ == diffEqual {
		return ""
	}

	aLine := 1
	bLine := 1
	var hunks []*diffHunk
	var current *diffHunk
	var preContext []diffLine
	var pendingContext []diffLine

	for _, op := range ops {
		switch op.typ {
		case diffEqual:
			for _, line := range op.lines {
				rec := diffLine{prefix: ' ', text: line}
				if current != nil {
					current.add(rec)
					pendingContext = append(pendingContext, rec)
					if len(pendingContext) > context {
						excess := pendingContext[len(pendingContext)-1]
						pendingContext = pendingContext[:len(pendingContext)-1]
						current.removeLast()
						preContext = append(preContext, excess)
						if len(preContext) > context {
							preContext = preContext[len(preContext)-context:]
						}
						hunks = append(hunks, current)
						current = nil
						pendingContext = nil
					}
				} else {
					preContext = append(preContext, rec)
					if len(preContext) > context {
						preContext = preContext[len(preContext)-context:]
					}
				}
				aLine++
				bLine++
			}
		case diffDelete:
			for _, line := range op.lines {
				if current == nil {
					current = startDiffHunk(preContext, aLine, bLine)
					preContext = nil
				}
				current.add(diffLine{prefix: '-', text: line})
				pendingContext = nil
				aLine++
			}
		case diffInsert:
			for _, line := range op.lines {
				if current == nil {
					current = startDiffHunk(preContext, aLine, bLine)
					preContext = nil
				}
				current.add(diffLine{prefix: '+', text: line})
				pendingContext = nil
				bLine++
			}
		}
	}

	if current != nil {
		hunks = append(hunks, current)
	}

	var b strings.Builder
	for _, h := range hunks {
		fmt.Fprintf(&b, "@@ -%s +%s @@\n", formatDiffRange(h.aStart, h.aLen), formatDiffRange(h.bStart, h.bLen))
		for _, line := range h.lines {
			fmt.Fprintf(&b, "%c%s\n", line.prefix, line.text)
		}
	}
	return b.String()
}

func splitLinesForDiff(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func diffSequence(a, b []string) []diffOp {
	n := len(a)
	m := len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var ops []diffOp
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = appendDiffOp(ops, diffOp{typ: diffEqual, lines: []string{a[i]}})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = appendDiffOp(ops, diffOp{typ: diffDelete, lines: []string{a[i]}})
			i++
		} else {
			ops = appendDiffOp(ops, diffOp{typ: diffInsert, lines: []string{b[j]}})
			j++
		}
	}
	for i < n {
		ops = appendDiffOp(ops, diffOp{typ: diffDelete, lines: []string{a[i]}})
		i++
	}
	for j < m {
		ops = appendDiffOp(ops, diffOp{typ: diffInsert, lines: []string{b[j]}})
		j++
	}
	return ops
}

func appendDiffOp(ops []diffOp, op diffOp) []diffOp {
	if len(ops) == 0 {
		return append(ops, op)
	}
	last := &ops[len(ops)-1]
	if last.typ == op.typ {
		last.lines = append(last.lines, op.lines...)
		return ops
	}
	return append(ops, op)
}

type diffLine struct {
	prefix byte
	text   string
}

type diffHunk struct {
	aStart int
	bStart int
	aLen   int
	bLen   int
	lines  []diffLine
}

func startDiffHunk(pre []diffLine, aLine, bLine int) *diffHunk {
	startA := aLine - len(pre)
	if startA < 1 {
		startA = 1
	}
	startB := bLine - len(pre)
	if startB < 1 {
		startB = 1
	}
	h := &diffHunk{
		aStart: startA,
		bStart: startB,
	}
	for _, rec := range pre {
		h.add(rec)
	}
	return h
}

func (h *diffHunk) add(rec diffLine) {
	switch rec.prefix {
	case ' ':
		h.aLen++
		h.bLen++
	case '-':
		h.aLen++
	case '+':
		h.bLen++
	}
	h.lines = append(h.lines, rec)
}

func (h *diffHunk) removeLast() {
	if len(h.lines) == 0 {
		return
	}
	last := h.lines[len(h.lines)-1]
	h.lines = h.lines[:len(h.lines)-1]
	switch last.prefix {
	case ' ':
		if h.aLen > 0 {
			h.aLen--
		}
		if h.bLen > 0 {
			h.bLen--
		}
	case '-':
		if h.aLen > 0 {
			h.aLen--
		}
	case '+':
		if h.bLen > 0 {
			h.bLen--
		}
	}
}

func formatDiffRange(start, length int) string {
	if length == 0 {
		return fmt.Sprintf("%d,0", start-1)
	}
	if length == 1 {
		return fmt.Sprintf("%d", start)
	}
	return fmt.Sprintf("%d,%d", start, length)
}
