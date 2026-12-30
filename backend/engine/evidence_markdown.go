package engine

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var conversationCitation = regexp.MustCompile(`\[(?:evidence|knowledge):[^\[\]\r\n]*\]`)

// Inspection reports double as notification bodies. Their evidence is stored separately.
func InspectionText(value string) string {
	return conversationCitation.ReplaceAllString(value, "")
}

// Keep examples in code blocks and inline code verbatim. Edit the original
// source so a bad marker cannot change the formatting of the rest of the reply.
func filterConversationCitations(output string, keep func(string) bool) string {
	if !conversationCitation.MatchString(output) {
		return output
	}
	source := []byte(output)
	doc := goldmark.DefaultParser().Parse(text.NewReader(source))
	var out strings.Builder
	offset := 0
	writeText := func(end int) {
		out.WriteString(conversationCitation.ReplaceAllStringFunc(output[offset:end], func(marker string) string {
			if keep(marker) {
				return marker
			}
			return ""
		}))
		offset = end
	}
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var start, end int
		switch n := node.(type) {
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			lines := node.Lines()
			if lines.Len() == 0 {
				return ast.WalkSkipChildren, nil
			}
			start, end = lines.At(0).Start, lines.At(lines.Len()-1).Stop
		case *ast.CodeSpan:
			first, ok := n.FirstChild().(*ast.Text)
			last, lastOK := n.LastChild().(*ast.Text)
			if !ok || !lastOK {
				return ast.WalkSkipChildren, nil
			}
			start, end = first.Segment.Start, last.Segment.Stop
		default:
			return ast.WalkContinue, nil
		}
		writeText(start)
		out.WriteString(output[start:end])
		offset = end
		return ast.WalkSkipChildren, nil
	})
	writeText(len(output))
	return out.String()
}
