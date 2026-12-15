# Goal and reader upgrade

Ship the desktop and orbd together. Replace a resident daemon only when idle. Keep the existing data directory and keychain. Never test downgrade or recovery on the user's only copy.

## Before enabling

1. Quiesce writes and snapshot the complete profile, including the SQLite database and its journal files, surfaces, plugin state and worktree references. Inventory schema versions, goal IDs, topics, request and task receipts, active asks, comment snapshots, delivery marks and links. Keep the snapshot private.
2. Exercise a copy with migrations 009 and 010. Reopen twice. Match current and archived outcomes to request and branch receipts. Compare terminal bodies and check each unresolved decision against its live owner. Stop rollout for duplicate receipt ownership, missing results, missing handlers or any work published into reading.
3. Check the authenticated local GET /surface/capabilities response for boards, actions and reader version 1. Verify /surface/actions across the entire archive of active items. Historical /feed/{legacy-id} links must resolve to their original document. Keep earlier posts in history until permission, rights, a valid preview and relevance can be established. A goal topic alone never proves current ownership.
4. Enable public reading sources separately in preferences. Validate both pages offline and after reconnect. Check the task owner and the story author separately. A user may leave reading unconfigured indefinitely.

## Recovery

Restore connectivity first. Reopening reconciles terminal task payloads and Goal heads. Inspect conflicts against the original receipt and document digests. Keep a conflicting staged document out of the stream. Never replay a task or a permission to repair a missing display update. Check the original owner for a submission with an unknown outcome.

For a product rollback, pause research, keep the receipt writer and compatibility routes, close both views and drain pending decisions through the original handlers. Preserve the whole upgraded profile. A previous executable may reject the new schema. Export and reconcile post-upgrade records, decisions, threads, attachments and task state before restoring the old snapshot to a separate directory. Reconcile external worktrees before resuming dispatch. Never run two writers against one profile.
