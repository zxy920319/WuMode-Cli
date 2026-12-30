## Save a confirmed change to the original draft

Only when asked to save, use `project save-draft` with JSON on stdin. Take project_id and version from clarification.unpublished. Use a fresh request_id UUID for a new edit. Example shape:

    {"project_id":"PROJECT_UUID","version":0,"request_id":"NEW_UUID","confirmed":true,"items":{"boundary":{"text":"Only adjust laundry start times","source":"manual","state":"accept"}}}

Send only agreed changes. Keys are mission, audience, outcome, tradeoff, boundary, verification and review. For a human answer use manual with accept, defer, ignore or pending. A suggestion must stay pending. Leave locked fields to the owner. Never copy a shortened preview or the transcript. On lost reply re-read before replaying identical input. On conflict compare revisions. A saved draft stays unpublished. The owner reviews it in Hub.
