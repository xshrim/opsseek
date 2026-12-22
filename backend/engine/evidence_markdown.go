package engine

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

type markdownReview struct {
	finding, limitation bool
}

func reviewMarkdownEvidence(output string, interactive bool, check func(string, bool) error) (markdownReview, error) {
	var review markdownReview
	source := []byte(output)
	doc := goldmark.New(goldmark.WithExtensions(extension.Table)).Parser().Parse(text.NewReader(source))
	var section string
	err := ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node.(type) {
		case *ast.Heading, *ast.Paragraph, *ast.TextBlock, *table.TableRow, *table.TableHeader:
		default:
			return ast.WalkContinue, nil
		}
		content := markdownEvidenceText(node, source)
		// Interactive citations are inline references, independent of layout.
		if interactive {
			return ast.WalkSkipChildren, check(content, evidenceCitationPattern.MatchString(content))
		}
		switch node.(type) {
		case *ast.Heading:
			section = content
			return ast.WalkSkipChildren, check(content, false)
		case *table.TableHeader:
			return ast.WalkSkipChildren, check(content, false)
		}
		if content == "" || content == "无" || content == "暂无" {
			return ast.WalkSkipChildren, nil
		}
		limited := strings.Contains(section, "待核实") || strings.Contains(section, "未核实") || strings.Contains(section, "限制") ||
			strings.HasPrefix(content, "待核实") || strings.HasPrefix(content, "未核实") || strings.HasPrefix(content, "未检查")
		suggestion := strings.Contains(section, "建议") || strings.Contains(section, "后续") ||
			strings.HasPrefix(content, "建议：") || strings.HasPrefix(content, "下一步：")
		claim := !limited && !suggestion
		review.finding = review.finding || claim
		review.limitation = review.limitation || limited || strings.Contains(content, "冲突") || strings.Contains(content, "超时") ||
			strings.Contains(content, "失败") || strings.Contains(content, "不可用") || strings.Contains(content, "未检查") || strings.Contains(content, "未核实")
		return ast.WalkSkipChildren, check(content, claim)
	})
	return review, err
}

func markdownEvidenceText(block ast.Node, source []byte) string {
	var out strings.Builder
	_ = ast.Walk(block, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n := node.(type) {
			case *ast.CodeSpan, *ast.Image:
				out.WriteByte(' ')
				return ast.WalkSkipChildren, nil
			case *table.TableCell:
				out.WriteByte(' ')
			case *ast.Text:
				out.Write(n.Value(source))
				if n.SoftLineBreak() || n.HardLineBreak() {
					out.WriteByte('\n')
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(out.String())
}
