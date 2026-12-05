// Package offset applies non-persistent camera-clock repair rules over raw
// scanned EXIF. Rules never mutate images rows; callers re-apply the same
// YAML each group/plan/apply run for idempotent effective capture times.
package offset

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"gopkg.in/yaml.v3"
)

// Action names.
const (
	ActionOffset   = "offset"
	ActionTimezone = "timezone"
)

var ruleNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Subject is the raw scanned facts a rule can match and transform.
type Subject struct {
	Name        string // basename
	RelPath     string // path within the source
	Source      string // source directory path (or basename)
	Camera      string // EXIF Make+Model block
	ExifCapture string // raw wall clock
	ExifOffset  string // raw zone
}

// Result is the effective capture after rules (or the raw values when none match).
type Result struct {
	Wall    string
	Offset  string
	Changed bool
	Rule    string // matching rule name when Changed
	Action  string
}

// Ruleset is a compiled, read-only offset configuration.
type Ruleset struct {
	Rules []compiledRule
}

type compiledRule struct {
	Name   string
	Action string
	By     time.Duration // offset action
	Zone   string        // timezone action
	Match  matcher
	Line   int
}

type matcher func(Subject) bool

type rawDoc struct {
	Version int       `yaml:"version"`
	Rules   []rawRule `yaml:"rules"`
}

type rawRule struct {
	Name   string         `yaml:"name"`
	Match  map[string]any `yaml:"match"`
	Action string         `yaml:"action"`
	By     string         `yaml:"by"`
	Zone   string         `yaml:"zone"`
}

// Load reads and compiles an offset-rules YAML file.
func Load(path string) (*Ruleset, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadBytes(data)
}

// LoadBytes compiles rules from YAML bytes.
func LoadBytes(data []byte) (*Ruleset, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var doc rawDoc
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("offset rules: %w", err)
	}
	return compileDoc(doc)
}

func compileDoc(doc rawDoc) (*Ruleset, error) {
	if doc.Version != 1 {
		return nil, fmt.Errorf("offset rules: version must be 1 (got %d)", doc.Version)
	}
	rs := &Ruleset{Rules: make([]compiledRule, 0, len(doc.Rules))}
	seen := map[string]bool{}
	for i, r := range doc.Rules {
		if r.Name == "" {
			return nil, fmt.Errorf("offset rules: rule #%d: name is required", i+1)
		}
		if !ruleNameRE.MatchString(r.Name) {
			return nil, fmt.Errorf("offset rules: rule %q: name must match %s", r.Name, ruleNameRE.String())
		}
		if seen[r.Name] {
			return nil, fmt.Errorf("offset rules: duplicate rule name %q", r.Name)
		}
		seen[r.Name] = true

		action := strings.TrimSpace(r.Action)
		cr := compiledRule{Name: r.Name, Action: action, Line: i + 1}
		switch action {
		case ActionOffset:
			if strings.TrimSpace(r.By) == "" {
				return nil, fmt.Errorf("offset rules: rule %q: action offset requires by", r.Name)
			}
			if strings.TrimSpace(r.Zone) != "" {
				return nil, fmt.Errorf("offset rules: rule %q: zone is only valid with action timezone", r.Name)
			}
			d, err := parseBy(r.By)
			if err != nil {
				return nil, fmt.Errorf("offset rules: rule %q: by: %w", r.Name, err)
			}
			cr.By = d
		case ActionTimezone:
			if strings.TrimSpace(r.Zone) == "" {
				return nil, fmt.Errorf("offset rules: rule %q: action timezone requires zone", r.Name)
			}
			if strings.TrimSpace(r.By) != "" {
				return nil, fmt.Errorf("offset rules: rule %q: by is only valid with action offset", r.Name)
			}
			zone, err := normalizeZone(r.Zone)
			if err != nil {
				return nil, fmt.Errorf("offset rules: rule %q: zone: %w", r.Name, err)
			}
			cr.Zone = zone
		default:
			return nil, fmt.Errorf("offset rules: rule %q: action must be offset or timezone (got %q)", r.Name, action)
		}

		m, err := compileMatch(r.Match, r.Name)
		if err != nil {
			return nil, err
		}
		cr.Match = m
		rs.Rules = append(rs.Rules, cr)
	}
	return rs, nil
}

func parseBy(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	// Allow a leading '+' for readability (+2h); ParseDuration rejects it.
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d == 0 {
		return 0, fmt.Errorf("must be non-zero")
	}
	return d, nil
}

func normalizeZone(z string) (string, error) {
	z = strings.TrimSpace(z)
	if z == "Z" || z == "z" {
		return "Z", nil
	}
	if len(z) < 3 || (z[0] != '+' && z[0] != '-') {
		return "", fmt.Errorf("want Z or ±HH:MM (got %q)", z)
	}
	body := z[1:]
	var hh, mm int
	switch {
	case len(body) == 5 && body[2] == ':':
		if _, err := fmt.Sscanf(body, "%02d:%02d", &hh, &mm); err != nil {
			return "", fmt.Errorf("want ±HH:MM (got %q)", z)
		}
	case len(body) == 4:
		if _, err := fmt.Sscanf(body, "%02d%02d", &hh, &mm); err != nil {
			return "", fmt.Errorf("want ±HHMM or ±HH:MM (got %q)", z)
		}
	case len(body) == 2:
		if _, err := fmt.Sscanf(body, "%02d", &hh); err != nil {
			return "", fmt.Errorf("want ±HH or ±HH:MM (got %q)", z)
		}
	default:
		return "", fmt.Errorf("want Z or ±HH:MM (got %q)", z)
	}
	if hh > 14 || mm > 59 {
		return "", fmt.Errorf("out of range (got %q)", z)
	}
	if hh == 0 && mm == 0 {
		return "Z", nil
	}
	return fmt.Sprintf("%c%02d:%02d", z[0], hh, mm), nil
}

func compileMatch(m map[string]any, ruleName string) (matcher, error) {
	if len(m) == 0 {
		return func(Subject) bool { return true }, nil
	}
	var parts []matcher
	for key, raw := range m {
		switch key {
		case "camera", "filename", "path", "source":
			pat, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("offset rules: rule %q: %s must be a string", ruleName, key)
			}
			pat = strings.TrimSpace(pat)
			if pat == "" {
				return nil, fmt.Errorf("offset rules: rule %q: %s must be non-empty", ruleName, key)
			}
			k := key
			p := pat
			parts = append(parts, func(s Subject) bool {
				var val string
				switch k {
				case "camera":
					val = s.Camera
				case "filename":
					val = s.Name
					if val == "" {
						val = baseName(s.RelPath)
					}
				case "path":
					val = strings.ReplaceAll(s.RelPath, "\\", "/")
				case "source":
					val = s.Source
				}
				ok, _ := doublestar.Match(p, val)
				if !ok && k == "source" {
					ok, _ = doublestar.Match(p, baseName(val))
				}
				return ok
			})
		default:
			return nil, fmt.Errorf("offset rules: rule %q: unknown match key %q", ruleName, key)
		}
	}
	return func(s Subject) bool {
		for _, fn := range parts {
			if !fn(s) {
				return false
			}
		}
		return true
	}, nil
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
