# Isolated context pilot

## Repeat a local model comparison

Use Python 3.10+ and a trusted offline llama.cpp server on loopback.
Use synthetic cases by default. For authorized local tests, check the
project, snapshot, reader, version and permissions for each input before
running. Remove private fields first. The additional pattern filter in
the runner cannot identify every form of sensitive text. Keep the
answers private and disable prompt logging on the local server.

Feed one JSON object per line. Each arm is a separate request. Use the
same four questions and define the expected facts before reviewing answers.
For example, with the local model ID `trial` on port 18094:

```powershell
$case = @{case="EX-1"; question="1.状态？2.完成了什么？3.未完成什么？4.下一步？"; arms=@{raw=@{state="blocked"; progress="首批完成"; remaining="尾批待查"}; preview="受阻。首批完成，尾批待查。先核对解除条件。"}}
$case | ConvertTo-Json -Compress -Depth 8 | python -X utf8 scripts/context_trial.py --model trial
```

Compare the currently authorized context, evidence and charter against
the prior preview and the new ticket-only default. Do not send failed
packages as empty answers. List failures and partial reads separately.
Record input tokens, elapsed inference time, completion status and per-question
hits. The runner does not retrieve tickets or write prompts to disk.
Run `python -B scripts/test_context_trial.py` for offline transport tests.

## In-process pilot

Run `go test ./cmd/wumode -run "^TestPilot" -count=1 -v` and
`go vet ./cmd/wumode`. Both passed on Windows amd64 with Go 1.27.5.
The tests use the CC-05 OLD-17 fixture, remote v1, context-facts v1 and
a synthetic Memory index. They call the production readPack path with
in-process transports. There is no scheduler, installation or deployment.

## Compatibility and rollback

A20 checks the unchanged legacy context body byte for byte, an older Hub's
partial preview and rejection of full without facts. In the shadow step
the caller receives the same legacy body. Only units, counts, byte totals,
elapsed time and bounded gap categories reach the shadow log.

The test enables CLI preview, leaves its access unchanged while the
independent Owner gate opens, then offers full. It withdraws full, closes
the Owner gate, withdraws CLI preview and checks the original context
again for manual handoff. Every phase rejects a denied caller after one
request. The transport rejects writes, replay keys and unlisted actions.
Owner behavior requires the separate Hub test. Set WUMODE_PILOT_OLD_EXE
to the absolute CC-02 Windows binary for the extra TestHandoffWindows
old-client check against the updated TLS fixture. No production flag changes
or real ticket transitions are made. This read-only test does not exercise
the old client's write protocol.

A32 scans package and metric output for seeded private material and
synthetic session and device IDs. The isolated working directory remains
empty. Notification, Waza, model and external log sinks are absent and
were not independently observed.

## Resource sample

Five warm-ups precede 100 byte-identical results in each mode. The first
50 measured calls use nearest-rank p95. No call failed or timed out.

| Mode | p95 | Requests | JSON bytes | Units | Sources |
| --- | ---: | ---: | ---: | ---: | ---: |
| Preview, Memory off | 502 µs | 9 | 11257 | 711 | 12 |
| Full, Memory required | 1.0394 ms | 18 | 14730 | 1345 | 13 |

Bytes count serialized request parameters and response objects at the
synthetic boundary. The duration includes the fixture and accounting.
Full uses one project-only chunk. HTTP framing, TLS, local profile loading,
LAN latency, real database load, cold start and cross-tool blind quality
are outside this measurement. Do not use these numbers to approve a
production rollout.
