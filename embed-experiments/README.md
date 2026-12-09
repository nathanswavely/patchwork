# Embed experiments: remove before merge

Screenshots and the browser check for the events embed
(docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md). Review
material only; nothing here is built or shipped.

- `host.html`: a stand-in for somebody else's website, served from another
  port so the frames are cross-origin (`python3 -m http.server 9090`).
- `check.js`: `node check.js <dir>` screenshots it and asserts no cookie,
  no storage, no script, and no request to any origin but the quilt's.
- `assertions.txt`: the last run.
- `host-visitor-light.png`, `host-visitor-dark.png`: the same page for a
  visitor whose own setting is light and dark.
- `settings-control.png`: the control in Patch Settings.
