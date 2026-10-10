# Working on this repository

This Windows desktop app uses a Vue 3 + Vite frontend, a Go desktop host, a Go download backend, and SQLite. See README.md for the current architecture; the original web console has been removed.

- Frontend source: frontend/src; public assets: frontend/public. Do not edit generated frontend/dist or dist/workbench/web.
- Desktop process lifecycle and local HTTP gateway: desktop. Keep preview modes (--manual-connect / --no-browser) from starting the capture engine.
- Backend API and download logic: internal/api, internal/handlers, internal/services.
- Database and migrations: internal/database. Keep persisted user data separate from generated build output.
- WeChat page bridge and injected scripts: internal/assets. These are runtime dependencies, independent of the removed web console.
- Build the full package with scripts/build-workbench.ps1. Native toolchain and embedded DLL restoration are documented in build-support/README.md.
- Frontend tests: npm test in frontend. Desktop tests: go test ./... in desktop. Browser integration: scripts/test-studio.cjs with offline fixtures. Package host smoke: scripts/test-studio-host.cjs.
- Preserve signed media URLs and string decode keys exactly. Download quality must reflect the actual available stream, not source metadata alone.
- Do not log credentials, signed media URLs, or decode keys. Do not change the user's system proxy or VPN configuration.
