## Recovery
Follow the error's next step. For manage, business or memory use `--errors json`.

- Timeout or write_unknown → read back before retrying. Keep the device,
  project, operation, JSON and request ID. Honor Retry-After.
- Conflict → refresh object, ancestors and version. A changed request needs a new ID.
- Denied, revoked or expired → stop affected work. See `wumode guide access`.
- Missing command → check version and capabilities. Sync skills only on request.

Continue independent work.
