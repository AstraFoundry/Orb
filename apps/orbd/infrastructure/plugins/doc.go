// Package plugins is orbd's plugin host (ADR 031). It installs folders and
// git checkouts, watches dev links, stages each generation, and projects
// the result into State. Plugin code runs only as a connector, a hook, or
// a sandboxed web entry.
package plugins
