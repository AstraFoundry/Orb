-- The Orb's design profile (ADR 028), as JSON; empty is the default look.
ALTER TABLE settings ADD COLUMN orb_style TEXT NOT NULL DEFAULT '';
