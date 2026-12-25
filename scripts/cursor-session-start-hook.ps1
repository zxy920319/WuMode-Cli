# Sample Cursor sessionStart command hook for `wumode initiate`.
# This file is a sample only; installing it into ~/.cursor/hooks.json is opt-in.
# It never calls a model, never modifies project.yaml, and never invents a random session id.

param(
  [string]$CliPath = "wumode"
)

$ErrorActionPreference = "Stop"

# Read optional hook JSON payload from stdin (Cursor may pass conversation_id/session_id).
$rawInput = ""
try {
  if ([Console]::IsInputRedirected) {
    $rawInput = [Console]::In.ReadToEnd()
  }
} catch {
  $rawInput = ""
}

$sessionArg = @()
if ($rawInput -and -not $env:WUMODE_SESSION_ID -and -not $env:WITCHUP_SESSION_ID -and -not $env:CODEX_THREAD_ID -and -not $env:ANTIGRAVITY_CONVERSATION_ID -and -not $env:CODEBUDDY_SESSION_ID) {
  try {
    $payload = $rawInput | ConvertFrom-Json
    if ($payload.conversation_id) {
      $sessionArg = @("--session", [string]$payload.conversation_id)
    } elseif ($payload.session_id) {
      $sessionArg = @("--session", [string]$payload.session_id)
    }
  } catch {
    # Leave session unset so `wumode initiate` reports no_session instead of guessing.
  }
}

try {
  $output = & $CliPath @sessionArg initiate 2>&1 | Out-String
  $parsed = $output | ConvertFrom-Json
  $context = [string]$parsed.pointer
} catch {
  $context = "WuMode initiate failed to run. Check CLI path and session identity before project work."
}

# Enforce the 800 Unicode code point cap using Rune counting when available.
if ([string]::IsNullOrEmpty($context)) {
  $context = "WuMode initiate returned no pointer. Run wumode initiate manually before project work."
} elseif ($context.EnumerateRunes) {
  $count = 0
  foreach ($r in $context.EnumerateRunes()) { $count++ }
  if ($count -gt 800) {
    throw "additional_context exceeds 800 Unicode code points ($count)"
  }
}

@{ additional_context = $context } | ConvertTo-Json -Compress
