package lint

import "strings"

type FileDirectives struct {
	Modules  []string
	Disabled map[string]bool
}

// parseDirectives scans leading `// tilint:<name> <args>` comment lines.
func parseDirectives(code string) FileDirectives {
	var d FileDirectives
	for _, line := range strings.Split(code, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "//") {
			break
		}
		comment := strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		if !strings.HasPrefix(comment, "tilint:") {
			continue
		}
		body := strings.TrimPrefix(comment, "tilint:")
		name, args, _ := strings.Cut(body, " ")
		name = strings.TrimSpace(name)

		switch name {
		case "modules":
			for _, m := range strings.Split(args, ",") {
				if mod := strings.TrimSpace(m); mod != "" {
					d.Modules = append(d.Modules, mod)
				}
			}
		case "disable":
			if d.Disabled == nil {
				d.Disabled = make(map[string]bool)
			}
			for _, rule := range strings.Split(args, ",") {
				if r := strings.TrimSpace(rule); r != "" {
					d.Disabled[r] = true
				}
			}
		}
	}
	return d
}
