// Package contextindex is Orb's on-demand recall of its own history.
//
// An Index searches turns, entries, tools, diffs, goals, and feed posts that
// Orb stored. It does not read another product's logs or an external database.
// Search misses are explicit so a model does not invent past events.
package contextindex
