package applypatch

import "strings"

func seekSequence(lines, pattern []string, start int, eof bool) (int, bool) {
	if len(pattern) == 0 {
		return start, true
	}
	if len(pattern) > len(lines) {
		return 0, false
	}
	searchStart := start
	if eof && len(lines) >= len(pattern) {
		searchStart = len(lines) - len(pattern)
	}
	if idx, ok := seekExact(lines, pattern, searchStart); ok {
		return idx, true
	}
	if idx, ok := seekStripTrailing(lines, pattern, searchStart); ok {
		return idx, true
	}
	if idx, ok := seekTrimmed(lines, pattern, searchStart); ok {
		return idx, true
	}
	if idx, ok := seekNormalized(lines, pattern, searchStart); ok {
		return idx, true
	}
	return 0, false
}

func seekExact(lines, pattern []string, start int) (int, bool) {
	for i := start; i <= len(lines)-len(pattern); i++ {
		match := true
		for j := range pattern {
			if lines[i+j] != pattern[j] {
				match = false
				break
			}
		}
		if match {
			return i, true
		}
	}
	return 0, false
}

func seekStripTrailing(lines, pattern []string, start int) (int, bool) {
	for i := start; i <= len(lines)-len(pattern); i++ {
		match := true
		for j := range pattern {
			if strings.TrimRight(lines[i+j], " \t") != strings.TrimRight(pattern[j], " \t") {
				match = false
				break
			}
		}
		if match {
			return i, true
		}
	}
	return 0, false
}

func seekTrimmed(lines, pattern []string, start int) (int, bool) {
	for i := start; i <= len(lines)-len(pattern); i++ {
		match := true
		for j := range pattern {
			if strings.TrimSpace(lines[i+j]) != strings.TrimSpace(pattern[j]) {
				match = false
				break
			}
		}
		if match {
			return i, true
		}
	}
	return 0, false
}

var unicodeNormalisations = map[rune]rune{
	0x2010: '-', 0x2011: '-', 0x2012: '-', 0x2013: '-', 0x2014: '-', 0x2015: '-', 0x2212: '-',
	0x2018: '\'', 0x2019: '\'', 0x201A: '\'', 0x201B: '\'',
	0x201C: '"', 0x201D: '"', 0x201E: '"', 0x201F: '"',
	0x00A0: ' ', 0x2002: ' ', 0x2003: ' ', 0x2004: ' ', 0x2005: ' ', 0x2006: ' ',
	0x2007: ' ', 0x2008: ' ', 0x2009: ' ', 0x200A: ' ', 0x202F: ' ', 0x205F: ' ', 0x3000: ' ',
}

func normaliseDiffString(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if mapped, ok := unicodeNormalisations[r]; ok {
			b.WriteRune(mapped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func seekNormalized(lines, pattern []string, start int) (int, bool) {
	for i := start; i <= len(lines)-len(pattern); i++ {
		match := true
		for j := range pattern {
			if normaliseDiffString(lines[i+j]) != normaliseDiffString(pattern[j]) {
				match = false
				break
			}
		}
		if match {
			return i, true
		}
	}
	return 0, false
}
