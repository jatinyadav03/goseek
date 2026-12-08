package crawler

import (
	"bufio"
	"strings"
)

// robotsRules holds the Allow/Disallow rules that apply to our user agent.
// Spec: RFC 9309 (Robots Exclusion Protocol).
type robotsRules struct {
	allow    []string
	disallow []string
}

// allowAll is used when a site has no robots.txt (404).
var allowAll = &robotsRules{}

// disallowAll is used when robots.txt returns a server error: RFC 9309 says
// to assume the whole site is off-limits in that case.
var disallowAll = &robotsRules{disallow: []string{"/"}}

// parseRobots extracts the rule group for agent. A group that names our
// agent wins over the "*" group; if neither exists, everything is allowed.
func parseRobots(body, agent string) *robotsRules {
	agent = strings.ToLower(agent)
	var (
		specific, wildcard *robotsRules
		current            []*robotsRules // groups the current rule lines belong to
		lastWasAgent       bool
	)
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)

		switch key {
		case "user-agent":
			if !lastWasAgent {
				current = nil // a new group starts
			}
			lastWasAgent = true
			ua := strings.ToLower(val)
			switch {
			case ua == "*":
				if wildcard == nil {
					wildcard = &robotsRules{}
				}
				current = append(current, wildcard)
			case ua != "" && strings.Contains(agent, ua):
				if specific == nil {
					specific = &robotsRules{}
				}
				current = append(current, specific)
			}
		case "allow", "disallow":
			lastWasAgent = false
			if val == "" { // "Disallow:" with no path means allow everything
				continue
			}
			for _, g := range current {
				if key == "allow" {
					g.allow = append(g.allow, val)
				} else {
					g.disallow = append(g.disallow, val)
				}
			}
		default:
			lastWasAgent = false
		}
	}
	if specific != nil {
		return specific
	}
	if wildcard != nil {
		return wildcard
	}
	return allowAll
}

// allowed applies the "longest match wins" rule; on a tie, Allow wins.
func (r *robotsRules) allowed(path string) bool {
	best, allow := -1, true
	for _, p := range r.disallow {
		if matchRobots(p, path) && len(p) > best {
			best, allow = len(p), false
		}
	}
	for _, p := range r.allow {
		if matchRobots(p, path) && len(p) >= best {
			best, allow = len(p), true
		}
	}
	return allow
}

// matchRobots matches a robots.txt pattern against a path. Patterns are
// prefixes, where '*' matches any run of characters and a trailing '$'
// anchors the pattern to the end of the path.
func matchRobots(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = pattern[:len(pattern)-1]
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, part := range parts[1:] {
		last := i == len(parts)-2
		if last && anchored {
			return strings.HasSuffix(rest, part)
		}
		j := strings.Index(rest, part)
		if j < 0 {
			return false
		}
		rest = rest[j+len(part):]
	}
	return !anchored || rest == ""
}
