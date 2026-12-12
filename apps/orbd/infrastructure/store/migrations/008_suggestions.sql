-- Starter prompts shown on Home while the conversation is empty, stored as a JSON array.
ALTER TABLE settings ADD COLUMN suggestions TEXT NOT NULL DEFAULT '';
