## Review a repeated correction

Only compare reports explicitly selected in the same project. Never mine private conversations. A normal report can remain unstructured. For an authorized structured report use `review create` or `review revise` as described in `guide evidence`. Its Body is the header below, one newline and one JSON object. Use short stable labels, verified references and minimal approved context. Mark any one-off exception with `Once:true`.

```text
wumode-correction/v1
{"Key":"check-binding","Scope":"checkout","Kind":"deterministic","Context":"project switch","Evidence":"case-7","Counterexample":"empty checkout","Expected":"no wrong-project writes","Once":false}
```

Pipe `{"input":{"Corrections":[{"ID":"REPORT_UUID","Revision":1}]}}` to `review corrections`. Supply one to eight distinct current reports. Conflicts require rereading the revision. On older Hubs use individual authorized `review get` reads. Stop on denial.

Review grouping by exact scope, key and kind. A single case warrants observation. Even repeated cases require checking independent sources and counterexamples. A fact suggests a lesson, a tradeoff a principle, a procedure a skill, and a deterministic error a test. Ignore, edit the report or propose a candidate referencing the exact revision. Preserve supporting report IDs. For an existing candidate check its latest version first. Never auto-approve, widen scope or copy a private draft.

Use the existing owner decision, action and implementation flow. Verify effect on a separate case. Keep unknown, unchanged, effective and regressed distinct. For regression propose revision or retirement to the owner. A project record does not update Memory. Only with separate permission use `memory work` and `guide work` in the original scope. Keep citation and adoption separate from evidence of effect. If Memory is off, use authorized reports only. Retain the original request key and body on lost receipts and read back before retrying.
