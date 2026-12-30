# Contributing to NEXUS

Use a feature branch. Run `make test` and include the relevant command output in the pull request. Changes to transport or persistence also need `make integration` against disposable Compose services. Keep the synthetic-only allowlist and stable ID contract intact. Explain any migration and test crash recovery before changing acknowledgment order.

For interface changes run `make e2e` and include desktop and phone captures. To reproduce the recording run `npm run record` in apps/dashboard after installing Chromium and starting the stack. This introduces a short simulated outage and thermal spike. Do not include real telemetry, secrets or externally licensed media without permission.
