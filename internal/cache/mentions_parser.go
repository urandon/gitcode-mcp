package cache

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const (
	mentionBodyLimit = 256 << 10
	mentionEdgeLimit = 512
)

// CommonMark resolves container termination, fence rules and multiline links
// before bare tracker tokens are considered. No renderer is used.
var mentionMarkdown = goldmark.New().Parser()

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

func extractMentions(body string, bodyBytes int64) ([]mentionLocator, string) {
	limit := ""
	if bodyBytes > mentionBodyLimit {
		limit = "body_bytes"
		body = body[:min(len(body), mentionBodyLimit)]
		// Truncating inside a paragraph could turn a multiline link into
		// apparent bare text. Parse only through a completed blank line.
		body = mentionParagraphPrefix(body)
	}
	if !strings.ContainsAny(body, "#!") {
		return nil, limit
	}
	doc := mentionMarkdown.Parse(text.NewReader([]byte(body)))
	seen := map[mentionLocator]struct{}{}
	var result []mentionLocator
	brackets := 0
	rawCode := ""
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Link, *ast.Image, *ast.AutoLink, *ast.CodeSpan, *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock:
			return ast.WalkSkipChildren, nil
		case *ast.Paragraph, *ast.Heading, *ast.TextBlock:
			brackets, rawCode = 0, ""
		case *ast.RawHTML:
			if v.Segments.Len() > 0 {
				first, last := v.Segments.At(0), v.Segments.At(v.Segments.Len()-1)
				rawCode = mentionHTMLCode(rawCode, body[first.Start:last.Stop])
			}
		case *ast.Text:
			if rawCode != "" || v.IsRaw() {
				return ast.WalkContinue, nil
			}
			more := scanMentionText(body, v.Segment.Start, v.Segment.Stop, &brackets, func(ref mentionLocator) bool {
				if _, duplicate := seen[ref]; duplicate {
					return true
				}
				if len(result) == mentionEdgeLimit {
					if limit == "" {
						limit = "distinct_targets"
					}
					return false
				}
				seen[ref] = struct{}{}
				result = append(result, ref)
				return true
			})
			if !more {
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	return result, limit
}

func mentionParagraphPrefix(body string) string {
	lastBlank, start := 0, 0
	for i := 0; i < len(body); i++ {
		if body[i] != '\n' {
			continue
		}
		if strings.Trim(body[start:i], " \t\r") == "" {
			lastBlank = i + 1
		}
		start = i + 1
	}
	return body[:lastBlank]
}

func mentionHTMLCode(open, tag string) string {
	if !strings.HasPrefix(tag, "<") || !strings.HasSuffix(tag, ">") {
		return open
	}
	s := tag[1 : len(tag)-1]
	s, closing := strings.CutPrefix(s, "/")
	for i, r := range s {
		if unicode.IsSpace(r) || r == '/' {
			s = s[:i]
			break
		}
	}
	s = strings.ToLower(s)
	if open != "" {
		if closing && s == open {
			return ""
		}
		return open
	}
	if !closing && !strings.HasSuffix(tag, "/>") {
		switch s {
		case "code", "pre", "script", "style":
			return s
		}
	}
	return ""
}

// Scan plain AST text, but validate a candidate against original bytes on
// either side. An AST node boundary is not a bare-mention boundary.
func scanMentionText(body string, start, stop int, brackets *int, add func(mentionLocator) bool) bool {
	for i := start; i < stop; {
		b := body[i]
		if *brackets == 0 && mentionURLPrefix(body[i:stop]) && mentionBoundaryBefore(body, i) {
			for i < stop {
				r, size := utf8.DecodeRuneInString(body[i:stop])
				if unicode.IsSpace(r) {
					break
				}
				i += size
			}
			continue
		}
		if *brackets == 0 && (b == '#' || b == '!') && mentionBoundaryBefore(body, i) {
			end := i + 1
			for end < stop && body[end] >= '0' && body[end] <= '9' {
				end++
			}
			if end > i+1 && mentionBoundaryAfter(body[end:]) {
				if number, err := strconv.ParseInt(body[i+1:end], 10, 64); err == nil && number > 0 {
					kind := "issue"
					if b == '!' {
						kind = "pull_request"
					}
					if !add(mentionLocator{kind, number}) {
						return false
					}
				}
			}
			i = end
			continue
		}
		if b == '[' && !mentionEscaped(body, i) {
			(*brackets)++
		} else if b == ']' && *brackets > 0 && !mentionEscaped(body, i) {
			(*brackets)--
		}
		i++
	}
	return true
}

func mentionEscapesStart(body string, i int) int {
	for i > 0 && body[i-1] == '\\' {
		i--
	}
	return i
}

func mentionEscaped(body string, i int) bool {
	return (i-mentionEscapesStart(body, i))%2 != 0
}

func mentionBoundaryBefore(body string, i int) bool {
	j := mentionEscapesStart(body, i)
	if (i-j)%2 != 0 {
		return false
	}
	if j == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(body[:j])
	return unicode.IsSpace(r) || strings.ContainsRune("({\"'«‘“,;", r)
}

func mentionBoundaryAfter(tail string) bool {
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
