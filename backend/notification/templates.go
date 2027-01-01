package notification

import (
	"fmt"
	html "html/template"
	"io"
	"strings"
	"sync"
	"text/template"
	"text/template/parse"
)

// TemplateCache shares immutable compiled programs, never event data or output.
// Keying by source and escape mode also invalidates edits across worker replicas.
type TemplateCache struct {
	mu      sync.Mutex
	entries map[templateKey]program
}

type templateKey struct {
	source string
	html   bool
}

type program interface {
	Execute(io.Writer, any) error
}

func (c *TemplateCache) compile(key templateKey) (program, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if parsed := c.entries[key]; parsed != nil {
		return parsed, nil
	}
	parsed, err := parseProgram(key, nil)
	if err != nil {
		return nil, err
	}
	const capacity = 128
	if c.entries == nil {
		c.entries = make(map[templateKey]program)
	}
	if len(c.entries) >= capacity {
		for old := range c.entries {
			delete(c.entries, old)
			break
		}
	}
	c.entries[key] = parsed
	return parsed, nil
}

func parseProgram(key templateKey, check func(parse.Node) error) (program, error) {
	var compiled program
	var root parse.Node
	var count int
	if key.html {
		t, err := html.New("body").Option("missingkey=error").Parse(key.source)
		if err != nil {
			return nil, err
		}
		compiled = t
		if check != nil {
			root, count = t.Tree.Root, len(t.Templates())
		}
	} else {
		t, err := template.New("text").Option("missingkey=error").Parse(key.source)
		if err != nil {
			return nil, err
		}
		compiled = t
		if check != nil {
			root, count = t.Tree.Root, len(t.Templates())
		}
	}
	if check != nil {
		if count != 1 {
			return nil, fmt.Errorf("不支持子模板")
		}
		if err := check(root); err != nil {
			return nil, err
		}
	}
	return compiled, nil
}

// ValidateTemplate checks the same parse tree that will render the sample.
func ValidateTemplate(source string, escape bool, fields map[string]any, check func(parse.Node) error) error {
	parsed, err := parseProgram(templateKey{source, escape}, check)
	if err != nil {
		return err
	}
	return parsed.Execute(&templateOutput{}, fields)
}

type templateOutput struct{ strings.Builder }

func (o *templateOutput) Write(p []byte) (int, error) {
	if o.Len()+len(p) > 512<<10 {
		return 0, fmt.Errorf("通知内容超过 512 KiB")
	}
	return o.Builder.Write(p)
}

func (c *TemplateCache) Render(source string, escape bool, fields map[string]any) (string, error) {
	parsed, err := c.compile(templateKey{source, escape})
	if err != nil {
		return "", err
	}
	var out templateOutput
	err = parsed.Execute(&out, fields)
	return out.String(), err
}
