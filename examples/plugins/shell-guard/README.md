# Shell guard

A tool.before hook. It denies `rm -rf /`, `git push --force`, and a `curl … | sh` pipe. Anything else is left alone. A broken hook does not block the tool.
