# Session start command hook

`wumode initiate` is a read-only local command that resolves the current checkout to an authorized Hub project and returns a short JSON status object with a `pointer` field (at most 800 Unicode code points).

Use a **command hook** (never a prompt hook) so the check runs locally without spending model tokens on full Instructions or charter text.

## Cursor (`~/.cursor/hooks.json`)

The sample script at `scripts/cursor-session-start-hook.ps1` is **not installed automatically**. To opt in at the user level (covering all projects without editing individual repositories), add a `sessionStart` entry to `~/.cursor/hooks.json`:

```json
{
  "version": 1,
  "hooks": {
    "sessionStart": [
      {
        "type": "command",
        "command": "pwsh -NoProfile -File \"C:/path/to/WuMode-Cli/scripts/cursor-session-start-hook.ps1\" -CliPath \"C:/path/to/wumode.exe\""
      }
    ]
  }
}
```

Replace `C:/path/to/...` with your actual paths.

### Session identity note

`wumode initiate` refuses to generate a random session ID. It resolves identity from `--session`, `WUMODE_SESSION_ID`, `WITCHUP_SESSION_ID`, `CODEX_THREAD_ID`, `ANTIGRAVITY_CONVERSATION_ID`, or `CODEBUDDY_SESSION_ID`.

The sample script also checks Cursor's hook stdin JSON for `conversation_id` or `session_id` if none of those environment variables are set. If your Cursor version does not pass a stable session ID, `wumode initiate` returns `status: "no_session"` cleanly—record that harness as lacking automatic session identity rather than minting a random ID.

## Uninstall

Remove the `sessionStart` entry from `~/.cursor/hooks.json` (or delete the file if it only contains this hook).

## Other harnesses

If a harness has no equivalent `sessionStart` command hook, call `wumode initiate` from that harness's official startup script or manually at session start, and record that it is not automatically enforced.

## Verifying pointer length (AC-7)

Note that `[System.Globalization.StringInfo]::ParseCombiningCharacters(...)` counts grapheme clusters (text elements) rather than strict Unicode code points. In PowerShell 7+ / .NET Core, prefer counting runes directly (or rely on `wumode initiate`'s built-in `utf8.RuneCountInString` check):

```powershell
$json = wumode initiate | ConvertFrom-Json
$count = 0; foreach ($r in $json.pointer.EnumerateRunes()) { $count++ }
if ($count -gt 800) { throw "pointer too long: $count" }
```
