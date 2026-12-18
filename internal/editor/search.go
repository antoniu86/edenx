package editor

import (
	"regexp"
	"strings"
)

// Match represents a found search result in the buffer
type Match struct {
	Start Pos
	End   Pos
}

// FindAll finds all occurrences of term in the buffer lines.
// When useRegex is true the term is compiled as a regular expression;
// an error is returned if the pattern is invalid.
func FindAll(lines []string, term string, caseInsensitive, useRegex bool) ([]Match, error) {
	if term == "" {
		return nil, nil
	}
	if useRegex || caseInsensitive {
		// Case-insensitive plain search also goes through regexp: lowering
		// the text could change its length and shift every match.
		pattern := term
		if !useRegex {
			pattern = regexp.QuoteMeta(term)
		}
		if caseInsensitive {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, err
		}
		return findAllRegex(lines, re), nil
	}

	// Plain substring search.
	var matches []Match
	for row, line := range lines {
		col := 0
		for col <= len(line) {
			idx := strings.Index(line[col:], term)
			if idx < 0 {
				break
			}
			start := col + idx
			matches = append(matches, Match{Start: Pos{row, start}, End: Pos{row, start + len(term)}})
			col = start + len(term)
		}
	}
	return matches, nil
}

func findAllRegex(lines []string, re *regexp.Regexp) []Match {
	var matches []Match
	for row, line := range lines {
		for _, loc := range re.FindAllStringIndex(line, -1) {
			matches = append(matches, Match{
				Start: Pos{row, loc[0]},
				End:   Pos{row, loc[1]},
			})
		}
	}
	return matches
}

// RegexExpand returns the replacement string with capture group references
// ($1, $2, $0 etc.) expanded using the submatches of re against src.
func RegexExpand(re *regexp.Regexp, src, repl string) string {
	idx := re.FindStringSubmatchIndex(src)
	if idx == nil {
		return repl
	}
	return string(re.ExpandString(nil, repl, src, idx))
}

// MatchContains returns true if pos falls within the match range
func MatchContains(m Match, row, col int) bool {
	p := Pos{row, col}
	return !posLess(p, m.Start) && posLess(p, m.End)
}
