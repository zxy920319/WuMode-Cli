<!-- topic deck -->
Use `assistant dispatch` only for requested development. Supply {"request_id":"NEW_UUID","input":{"TicketID":"UUID","SnapshotID":"UUID","TicketVersion":1,"DeviceID":"UUID","LeaseID":"UUID","Agent":"codex","context_mode":"normal"}} with the actual current values. Retain the requested provider confirmations. For `assistant history` send {"input":{"TicketID":"UUID"}}. Match the original dispatch ID before relying on any result.
Check the requested device, execution, expiry and scope of the specific
desktop delegation. A Hub or Vault grant does not authorize Desktop. Verify
installed client support and the current project contract before using
`wumode desktop`. Do not infer completion from an offer, a receipt or a
cancel request. Reconcile the original attempt before retrying. Do not repeat
a one-shot action, change devices or claim an external process has stopped
without evidence. Report unavailable capabilities and proceed with independent
work within scope.
