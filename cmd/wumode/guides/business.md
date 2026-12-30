## Business operations

For a `manage business <operation>` entry in `capabilities`, use the same
prefix and `business <operation>`. Pass one object on stdin. Reads such as
`business workspace.records` take `{}` or `{"input":{...}}`. For writes,
include a fresh outer `request_id` UUID and current versions in `input`.
Never supply an actor or project ID. Read back the target after a write.

Workspace access covers repository binding, reviews, development dispatch,
record updates and calendar notifications. Submit the requested operation
directly. Keep the selected device, provider, project and current versions.
Record only actual user decisions. Do not grant new access or enable a
disconnected integration. On uncertain delivery, read back the target and
retry only the identical input and request_id in the original session.
Stop on denial or revocation. Never open owner routes for these operations.

`board.stream` takes no `After`. Compare `row_version` per ticket in each
full project snapshot of `{ticket_key,id,state,row_version}`.
`calendar.personal.due` changes a ticket in the selected project only.
For `assistant.answerDevelopment`, `assistant.controlDevelopment` and
`assistant.cancelDevelopment`, put the original dispatch ID in
`input.RequestID` and use a distinct outer `request_id`.
