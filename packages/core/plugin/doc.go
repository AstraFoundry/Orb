// Package plugin checks Orb Plugin Spec v1 (docs/plugins/spec.md).
// A plugin is a folder of data: a manifest, skills, prompts, views, and
// the commands Orb may run. This package parses and checks that data,
// composes prompt slots, resolves settings patches, and keeps the scope
// that a running plugin's effects are disposed with. It does not run
// plugin code.
package plugin
