// Package proactive is what Orb does on its own: time triggers and reminders
// (cron, once, recurrence), audio/visual monitors with conditions checked on
// a fixed cadence (1 fps, two-second chunks), URL/path watches with
// unchanged-content suppression, and event-driven reactions to agent
// sessions. Notifications wait for the conversation and playback to finish.
// Triggers Orb proposes stay off until the user arms them. Aligned with
// Qwen-Live-Harness Proactive and qwen-audio-agent reminders.
package proactive
