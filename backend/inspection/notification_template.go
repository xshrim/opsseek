package inspection

import (
	"fmt"
	"strings"

	"text/template/parse"

	"opsseek/backend/notification"
)

// Bound work for user-authored templates. Only event data is exposed.
func checkTemplateNode(node parse.Node, fields map[string]string, depth int) error {
	visit := func(n parse.Node) error { return checkTemplateNode(n, fields, depth+1) }
	if depth > 40 {
		return fmt.Errorf("模板嵌套过深")
	}
	switch n := node.(type) {
	case *parse.ListNode:
		if n != nil {
			for _, child := range n.Nodes {
				if err := visit(child); err != nil {
					return err
				}
			}
		}
	case *parse.ActionNode:
		return visit(n.Pipe)
	case *parse.PipeNode:
		for _, cmd := range n.Cmds {
			if err := visit(cmd); err != nil {
				return err
			}
		}
	case *parse.CommandNode:
		for _, arg := range n.Args {
			if err := visit(arg); err != nil {
				return err
			}
		}
	case *parse.IfNode:
		return visit(&n.BranchNode)
	case *parse.WithNode:
		return visit(&n.BranchNode)
	case *parse.RangeNode:
		if len(n.Pipe.Cmds) != 1 || len(n.Pipe.Cmds[0].Args) != 1 {
			return fmt.Errorf("仅支持遍历标签和未核实项")
		}
		arg := n.Pipe.Cmds[0].Args[0].String()
		if arg != ".labels" && arg != ".unchecked" {
			return fmt.Errorf("仅支持遍历标签和未核实项")
		}
		return visit(&n.BranchNode)
	case *parse.BranchNode:
		if err := visit(n.Pipe); err != nil {
			return err
		}
		if err := visit(n.List); err != nil {
			return err
		}
		return visit(n.ElseList)
	case *parse.FieldNode:
		if _, ok := fields[n.Ident[0]]; !ok {
			return fmt.Errorf("未知事件字段 %s", n.Ident[0])
		}
	case *parse.TemplateNode:
		return fmt.Errorf("不支持调用子模板")
	}
	return nil
}

type templateLabels map[string]string

func (l templateLabels) String() string { return Event{TaskLabels: l}.fields()["labels"] }

type templateUnchecked []string

func (l templateUnchecked) String() string { return Event{Unchecked: l}.fields()["unchecked"] }
func templateData(event Event, fields map[string]string) map[string]any {
	data := make(map[string]any, len(fields))
	for k, v := range fields {
		data[k] = v
	}
	data["labels"] = templateLabels(event.TaskLabels)
	data["unchecked"] = templateUnchecked(event.Unchecked)
	data["duration"] = event.Duration
	return data
}
func validateNotificationTemplate(format, value string) error {
	fields := Event{}.fields()
	return notification.ValidateTemplate(value, format == "html", templateData(Event{}, fields), func(root parse.Node) error { return checkTemplateNode(root, fields, 0) })
}

func (s *store) renderNotificationTemplate(target NotificationTarget, data map[string]any) (string, string, error) {
	subject, err := s.templates.Render(target.SubjectTemplate, false, data)
	if err != nil {
		return "", "", err
	}
	subject = strings.Join(strings.Fields(subject), " ")
	body, err := s.templates.Render(target.BodyTemplate, target.BodyFormat == "html", data)
	if err != nil {
		return "", "", err
	}
	if subject == "" || strings.TrimSpace(body) == "" {
		return "", "", fmt.Errorf("通知标题或内容为空")
	}
	return subject, body, nil
}
