# docker

This directory is a placeholder for Docker assets.

## Adjust to your project

Add the following files as needed:

- `Dockerfile` — application image build instructions.
- `Dockerfile.frontend` / `Dockerfile.backend` — use when frontend and backend have separate builds.
- `docker-compose.yml` — orchestrates the app, database, cache, and other services locally.
- `.dockerignore` — exclude `node_modules`, `.git`, build artifacts, and similar.

## Notes

- Use multi-stage builds to keep production images small.
- Do not bake secrets into images.
- Keep root images minimal; run the app as a non-root user when possible.
