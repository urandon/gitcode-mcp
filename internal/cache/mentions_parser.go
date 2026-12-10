package cache

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	mentionBodyLimit = 256 << 10
	mentionEdgeLimit = 512
)

type mentionLocator struct {
	kind   string
	number int64
}

func mentionSource(kind string) bool {
	switch kind {
	case "issue", "issue_comment", "pull_request", "pr_comment":
		return true
	default:
		return false
	}
}

// extractMentions recognizes conservative bare tracker references, not all
// Markdown or GitCode link syntax. Keep each scan linear in a bounded window.
func extractMentions(body string, bodyBytes int64) ([]mentionLocator, string) {
	limit := ""
	if bodyBytes > mentionBodyLimit {
		limit = "body_bytes"
		body = body[:min(len(body), mentionBodyLimit)]
		// Do not search a partial final line or produce a cut-off locator.
		body = body[:strings.LastIndexByte(body, '\n')+1]
	}
	var result []mentionLocator
	seen := map[mentionLocator]struct{}{}
	var fence byte
	var fenceSize, inlineSize int
	for body != "" {
		var line string
		line, body, _ = strings.Cut(body, "\n")
		line = strings.TrimSuffix(line, "\r")
		mark, n, tail := mentionFence(line)
		if fence != 0 {
			if mark == fence && n >= fenceSize && strings.TrimSpace(tail) == "" {
				fence, fenceSize = 0, 0
			}
			continue
		}
		if n >= 3 && (mark != '`' || !strings.ContainsRune(tail, '`')) {
			fence, fenceSize, inlineSize = mark, n, 0
			continue
		}
		if strings.TrimSpace(line) == "" {
			inlineSize = 0
			continue
		}
		var brackets, destination int
		lastAngle := strings.LastIndexByte(line, '>')
		for i := 0; i < len(line); {
			b := line[i]
			if b == '`' && brackets == 0 && destination == 0 {
				j := i + mentionRun(line[i:], b)
				if inlineSize == 0 {
					inlineSize = j - i
				} else if inlineSize == j-i {
					inlineSize = 0
				}
				i = j
				continue
			}
			if inlineSize > 0 {
				i++
				continue
			}
			if b == '\\' && i+1 < len(line) && mentionPunctuation(line[i+1]) {
				i += 2
				continue
			}
			if destination > 0 {
				if b == '(' {
					destination++
				} else if b == ')' {
					destination--
				}
				i++
				continue
			}
			switch b {
			case '[':
				brackets++
			case ']':
				if brackets > 0 {
					brackets--
					if brackets == 0 && i+1 < len(line) && line[i+1] == '(' {
						destination = 1
						i += 2
						continue
					}
				}
			}
			if brackets > 0 {
				i++
				continue
			}
			// Mask explicit URI tokens and angle-bracket autolinks/HTML.
			if b == '<' && i < lastAngle {
				if j := strings.IndexByte(line[i+1:], '>'); j >= 0 {
					i += j + 2
					continue
				}
			}
			if mentionURLPrefix(line[i:]) && mentionStart(line, i) {
				for i < len(line) {
					r, size := utf8.DecodeRuneInString(line[i:])
					if unicode.IsSpace(r) {
						break
					}
					i += size
				}
				continue
			}
			if (b != '#' && b != '!') || !mentionStart(line, i) {
				i++
				continue
			}
			end := i + 1
			for end < len(line) && line[end] >= '0' && line[end] <= '9' {
				end++
			}
			if end == i+1 || !mentionEnd(line[end:]) {
				i = end
				continue
			}
			number, err := strconv.ParseInt(line[i+1:end], 10, 64)
			i = end
			if err != nil || number <= 0 {
				continue
			}
			kind := "issue"
			if b == '!' {
				kind = "pull_request"
			}
			loc := mentionLocator{kind, number}
			if _, duplicate := seen[loc]; duplicate {
				continue
			}
			if len(result) == mentionEdgeLimit {
				if limit == "" {
					limit = "distinct_targets"
				}
				return result, limit
			}
			seen[loc] = struct{}{}
			result = append(result, loc)
		}
	}
	return result, limit
}

func mentionPunctuation(b byte) bool {
	return b >= '!' && b <= '/' || b >= ':' && b <= '@' || b >= '[' && b <= '`' || b >= '{' && b <= '~'
}

func mentionRun(s string, b byte) int {
	i := 0
	for i < len(s) && s[i] == b {
		i++
	}
	return i
}

func mentionFence(line string) (byte, int, string) {
	line = strings.TrimLeft(line, " \t")
	// Recognize ordinary blockquote and list marker prefixes as well as
	// indented continuation lines. This is intentionally not an AST parser.
	for strings.HasPrefix(line, ">") {
		line = strings.TrimLeft(line[1:], " \t")
	}
	if len(line) >= 2 && strings.ContainsRune("-+*", rune(line[0])) && line[1] == ' ' {
		line = strings.TrimLeft(line[2:], " \t")
	} else {
		i := 0
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
		}
		if i > 0 && i+1 < len(line) && (line[i] == '.' || line[i] == ')') && line[i+1] == ' ' {
			line = strings.TrimLeft(line[i+2:], " \t")
		}
	}
	if len(line) == 0 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, ""
	}
	n := mentionRun(line, line[0])
	return line[0], n, line[n:]
}

func mentionStart(line string, i int) bool {
	// Only even backslash runs reach this scanner as unescaped markers.
	for i > 0 && line[i-1] == '\\' {
		i--
	}
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(line[:i])
	return unicode.IsSpace(r) || strings.ContainsRune("({\"'«‘“,;", r)
}

func mentionEnd(tail string) bool {
	if tail == "" {
		return true
	}
	r, n := utf8.DecodeRuneInString(tail)
	if r == '.' && n < len(tail) {
		next, _ := utf8.DecodeRuneInString(tail[n:])
		return unicode.IsSpace(next) || strings.ContainsRune(")]}\"'»’”", next)
	}
	return unicode.IsSpace(r) || strings.ContainsRune(".,;:!?)}\"'»’”", r)
}

func mentionURLPrefix(tail string) bool {
	for _, prefix := range [...]string{"www.", "mailto:", "//"} {
		if len(tail) >= len(prefix) && strings.EqualFold(tail[:len(prefix)], prefix) {
			return true
		}
	}
	asciiLetter := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	if len(tail) == 0 || !asciiLetter(tail[0]) {
		return false
	}
	for i := 1; i < min(len(tail), 32); i++ {
		b := tail[i]
		if b == ':' {
			return strings.HasPrefix(tail[i:], "://")
		}
		if !(asciiLetter(b) || b >= '0' && b <= '9' || b == '+' || b == '-' || b == '.') {
			break
		}
	}
	return false
}
