# 030. Select a model per worker

## Status

Accepted

## Context

Two branches assigned to the same mounted agent may need different models. The agent's own account and model catalog determine which IDs are available.

## Decision

The Main Agent sees the model IDs from each ready ACP agent's probe. `dispatch_agent` accepts an optional `model` for an isolated goal branch. A new branch without a selection uses the mounted agent's default. An explicit selection is part of the assignment's identity and is stored on the branch and its confirmed session binding. A rerun with the same agent inherits that selection unless another model is specified.

Orb validates the exact ID against the live worker session's options. It applies and confirms the selection before sending work, including when resuming a pinned session. If the agent cannot confirm the selection, the dispatch fails with a model error. Switching a branch to another model requires a fresh session. Older bindings with no pinned model continue to follow the provider's session behavior.

## References

Orca [seeds a worker session with its requested model](https://github.com/stablyai/orca/blob/c06459a8ae01ad0ef85b946c869cf5449a882263/src/main/runtime/rpc/methods/orchestration/structured-workers/orchestration-structured-worker-session.ts#L135-L187). Orb applies that behavior over ACP using the mounted agent's own model option.
