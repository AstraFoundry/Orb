// Package perception gathers context continuously: the screen (an on-demand
// snapshot analysed by a visual sub-agent, or a live feed at 1 fps 720p), the
// voice stream, and agent execution events, and turns them into bounded
// context items for the Main Agent and the realtime session. Screen capture
// is a host action; this package never touches OS APIs. Aligned with
// Qwen-Live-Harness's On Demand / Live Feed visual modes.
package perception
