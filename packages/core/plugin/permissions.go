package plugin

import (
	"fmt"
	"net/url"
	"strings"

	"orb.local/core/domain"
)

// ErrPermission is a permission string Orb does not grant.
var ErrPermission = fmt.Errorf("unknown permission")

var scopedPermissions = map[domain.PermissionKind]bool{
	domain.PermitNetwork: true,
	domain.PermitRead:    true,
	domain.PermitWrite:   true,
	domain.PermitSecrets: true,
}

var permissionOrder = []domain.PermissionKind{
	domain.PermitRead, domain.PermitWrite, domain.PermitNetwork, domain.PermitSecrets,
	domain.PermitExec, domain.PermitFeed, domain.PermitSpeak, domain.PermitSettings,
	domain.PermitHarness, domain.PermitWindow,
}

// ParsePermission reads kind or kind:scope.
func ParsePermission(s string) (domain.PluginPermission, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return domain.PluginPermission{}, fmt.Errorf("%w", ErrPermission)
	}
	kind, scope, ok := splitPermission(s)
	if !ok {
		return domain.PluginPermission{}, fmt.Errorf("%w: %s", ErrPermission, s)
	}
	if scopedPermissions[kind] {
		if scope == "" {
			return domain.PluginPermission{}, fmt.Errorf("%s needs a scope", kind)
		}
		if strings.ContainsAny(scope, "\n\r") {
			return domain.PluginPermission{}, fmt.Errorf("%s scope is not a single line", kind)
		}
	} else if scope != "" {
		return domain.PluginPermission{}, fmt.Errorf("%s takes no scope", kind)
	}
	return domain.PluginPermission{Kind: kind, Scope: scope}, nil
}

// FormatPermission writes kind or kind:scope.
func FormatPermission(p domain.PluginPermission) string {
	if p.Scope == "" {
		return string(p.Kind)
	}
	return string(p.Kind) + ":" + p.Scope
}

func splitPermission(s string) (domain.PermissionKind, string, bool) {
	for _, kind := range permissionOrder {
		name := string(kind)
		if s == name {
			return kind, "", true
		}
		if strings.HasPrefix(s, name+":") {
			return kind, s[len(name)+1:], true
		}
	}
	return "", "", false
}

// Required is the permission set the contributions need (spec §4 and §6).
func Required(m Manifest) []domain.PluginPermission {
	var out []domain.PluginPermission
	add := func(p domain.PluginPermission) {
		if !covers(out, p) {
			out = append(out, p)
		}
	}
	for _, connector := range m.Contributes.Connectors {
		if connector.Command != "" {
			add(domain.PluginPermission{Kind: domain.PermitExec})
		}
		if connector.URL != "" {
			if host := permissionHost(connector.URL); host != "" {
				add(domain.PluginPermission{Kind: domain.PermitNetwork, Scope: host})
			}
		}
		if connector.Secret != "" {
			add(domain.PluginPermission{Kind: domain.PermitSecrets, Scope: connector.Secret})
		}
	}
	if len(m.Contributes.Prompts) > 0 {
		add(domain.PluginPermission{Kind: domain.PermitHarness})
	}
	for _, patch := range m.Contributes.Patches {
		if strings.HasPrefix(patch.Plugin, "orb.") {
			add(domain.PluginPermission{Kind: domain.PermitHarness})
			break
		}
	}
	if len(m.Contributes.Hooks) > 0 {
		add(domain.PluginPermission{Kind: domain.PermitExec})
	}
	if len(m.Contributes.Cards)+len(m.Contributes.Pages)+len(m.Contributes.Blocks)+len(m.Contributes.Tools)+len(m.Contributes.Themes) > 0 {
		add(domain.PluginPermission{Kind: domain.PermitWindow})
	}
	return out
}

// Missing returns required permissions that declared does not include.
func Missing(declared, required []domain.PluginPermission) []domain.PluginPermission {
	var out []domain.PluginPermission
	for _, need := range required {
		if !covers(declared, need) {
			need.Granted = false
			out = append(out, need)
		}
	}
	return out
}

// Widened returns permissions in next that live does not already grant.
func Widened(live, next []domain.PluginPermission) []domain.PluginPermission {
	var out []domain.PluginPermission
	for _, need := range next {
		if !covers(live, need) {
			need.Granted = false
			out = append(out, need)
		}
	}
	return out
}

func covers(have []domain.PluginPermission, need domain.PluginPermission) bool {
	for _, item := range have {
		if item.Kind == need.Kind && item.Scope == need.Scope {
			return true
		}
	}
	return false
}

func permissionHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func declaredPermissions(values []string) ([]domain.PluginPermission, []domain.PluginProblem) {
	var out []domain.PluginPermission
	var problems []domain.PluginProblem
	for _, value := range values {
		perm, err := ParsePermission(value)
		if err != nil {
			problems = append(problems, problem(manifestFile, 0, err.Error(), "Use kind or kind:scope."))
			continue
		}
		out = append(out, perm)
	}
	return out, problems
}
