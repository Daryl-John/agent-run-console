# Claude Code integration

## Hook (works today)

Add this to `.claude/settings.json` in a repo (or `~/.claude/settings.json` for every repo), with the path pointing at your clone:

```json
{
  "hooks": {
    "SessionStart": [
      { "hooks": [{ "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/session_start.py" }] }
    ],
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/user_prompt_submit.py" }] }
    ],
    "PostToolUse": [
      {
        "matcher": ".*",
        "hooks": [
          { "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/post_tool_use.py" }
        ]
      }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/session_end.py" }] }
    ]
  }
}
```

What each hook sends, and when:

- `SessionStart` (`session_start.py`): `POST /api/runs` with task, model, source, repo and branch, unless the session already has a cached run (resume, compact). Nothing else.
- `UserPromptSubmit` (`user_prompt_submit.py`): sends nothing unless `CONSOLE_LOG_IO=1`. With it, each prompt is one step, exactly `{"kind":"model","name":"user_prompt","input":"<redacted, truncated prompt>","latency_ms":0}`, with no `output`, tokens or error. Like `PostToolUse`, it creates the session's run first if none is cached. Blank prompts are skipped.
- `PostToolUse` (`post_tool_use.py`): one step per tool call (tool name; redacted and truncated inputs and outputs only with `CONSOLE_LOG_IO=1`). If the session has no run yet, for example without the SessionStart hook, the first tool call creates it.
- `SessionEnd` (`session_end.py`): `POST /api/runs/{id}/finish` with `{"status":"done"}`, once, then the cache file is removed. Every end reason (`clear`, `logout`, `prompt_input_exit`, `other`) becomes `done`, because the payload carries no pass or fail signal. A resumed session starts a new run. With no cached run nothing is sent, and a 404 or 409 is ignored.

The session id, `cwd`, start source, end reason, transcript path, `permission_mode` and `hook_event_name` are never sent.

Each Claude Code session becomes a run with source `claude_code`, tagged with the repo and branch. Tool inputs and outputs are only sent if you set `CONSOLE_LOG_IO=1`, and then only after redaction and truncation (below). Set `CONSOLE_API` if the console isn't on `localhost:8080`.

### Inputs and outputs (`CONSOLE_LOG_IO=1`)

- Without `CONSOLE_LOG_IO=1` (unset, or any value other than `1`) a step is exactly `{"kind","name","latency_ms"}`. No input or output is sent.
- With `CONSOLE_LOG_IO=1` the step also carries `input` (`tool_input`) and `output` (`tool_response`). Both pass through `redact.py` first. Raw values are never sent. If redaction fails, the step is dropped and the hook still exits 0.

Redaction is **best-effort**. Use `CONSOLE_LOG_IO=1` only where leaking a missed secret to the console is acceptable. Every string value, at any depth, is redacted. Dict keys and non-string values are kept. Each string is first cut to 65536 characters, and the rest is dropped.

What is redacted:

- `KEY=value` pairs, optionally after `export `, also written `KEY = value` or `KEY:value` (no space after the colon). The key is an identifier whose name contains, in any case, `TOKEN`, `SECRET`, `KEY`, `PASSWORD`, `PASSWD`, `PASS`, `PWD`, `PW`, `CREDENTIAL`, `AUTH` or `PRIVATE`. The value can be single-quoted or double-quoted (backslash-escaped quotes inside are handled) or unquoted (up to whitespace). It becomes `KEY=[REDACTED]`. `PWD=/path` is redacted too.
- Command-line flags whose name contains one of those words, with the value after a space: `--password hunter2` becomes `--password [REDACTED]`. (`--password=...` is the `KEY=value` case.)
- `Authorization:` headers (any case, any scheme). The rest of the line, or up to a closing quote such as in `curl -H "Authorization: Bearer x"`, becomes `Authorization: [REDACTED]`. `Cookie:`, `Set-Cookie:`, `X-Api-Key:` and `X-Auth-Token:` headers are handled the same way and keep their name.
- URL passwords: in `scheme://user:password@host` the text after the first `:` up to the first `@` becomes `[REDACTED]`, when the password has no `@` or `/` in it.
- `curl -u user:password` and `--user user:password` (a `-u` value without a colon is left alone).
- Token prefixes, replaced whole with `[REDACTED]`: `sk-ant-` and `sk-` (20+ chars of `A-Za-z0-9_-`), `sk_live_` and `sk_test_` (10+ alphanumerics), `ghp_` `gho_` `ghu_` `ghs_` `ghr_` (20+ alphanumerics), `github_pat_` (20+ of `A-Za-z0-9_`), `xoxa-` `xoxb-` `xoxp-` `xoxr-` (10+ of `A-Za-z0-9-`), `AKIA` plus exactly 16 of `0-9A-Z`, `glpat-` (20+ of `A-Za-z0-9_-`), `AIza` plus 35 of `A-Za-z0-9_-`, `npm_` (20+ alphanumerics), and JWTs (`eyJ....eyJ....signature`). A token glued to a letter or digit before it is not matched.
- PEM private keys: `-----BEGIN ... PRIVATE KEY-----` through the matching END line (or to the end of the string if there is none) becomes `[REDACTED PRIVATE KEY]`.
- Env files: when `tool_input.file_path` has the basename `.env`, `.envrc`, `.env.<suffix>` or `<name>.env` (for example `.env.local`, `prod.env`), every string value in the input and output becomes `[REDACTED .env content]`. This covers Read, Write and Edit. Only `file_path` is looked at, not `path` or `notebook_path`.

Sent as is, for every tool: dict **keys**, and the **values** of `file_path` and `filePath` (so a secret in a key or a path is sent). Numbers, booleans and null are also sent as is.

Truncation happens after redaction, to input and output separately. If `json.dumps` of the value is longer than 8192 characters, the value is replaced by one string, not structured JSON: the first 8192 characters of that JSON, then `\n[truncated: <total> chars, showing first 8192]`. Shorter values are sent unchanged as structured JSON. The total counts the redacted, pre-capped value.

Not covered:

- Secrets with no known prefix and no secret-looking key name.
- Secrets split across lines or encoded (base64, URL-encoded, hex).
- Secret-looking JSON keys such as `{"password": "..."}` or `{"Authorization": "Bearer ..."}`: the value is sent as is unless its text matches a pattern above.
- `KEY: value` YAML-style pairs with a space after the colon.
- A bare `Bearer <token>` without an `Authorization:` header.
- Secret files other than the env files above, for example `credentials.json`, `*.pem` files read by path, `~/.aws/credentials` and `.npmrc`.
- `.env` contents reached by other tools (`Bash cat .env`, Grep, MultiEdit, NotebookEdit), or by a path key other than `file_path`.
- URL passwords that contain `@` or `/` (`postgres://u:p@ss...@host` leaves `@ss...@host` in the output), passwords in URLs without a scheme, and `-u`/`--user` values without a colon.
- Password flags written as `mysql -p<secret>`, `mysql -p <secret>` or `sshpass -p <secret>`, and `curl -uadmin:<secret>` with the value glued to `-u`.
- A space before the colon or equals sign in the colon forms: `Authorization : x`, `Cookie : x`, `API_KEY : v` and `API_KEY :v` are not redacted. (`KEY = value` with spaces around `=` is.)
- Env-style files whose name differs in case or form: `.ENV` and `.flaskenv` are not treated as env files.
- Unquoted `KEY=value` values stop at whitespace, so a value continued on the next line is not redacted.
- Dict keys and `file_path`/`filePath` values (see above).
- Anything in the first 8192 characters that matches none of the patterns.
- Everything listed under "Prompts" above, for user prompts.

### Prompts (`UserPromptSubmit`, `CONSOLE_LOG_IO=1`)

The prompt goes through the same `redact.py` redaction and the same 8192-character truncation as tool input (see above). Prompts are free text, so redaction is much weaker here than for `KEY=value` pairs and tool calls. It cannot catch:

- Secrets typed or pasted in prose with no known key name or token prefix, for example "my password is hunter2".
- `password: hunter2` with a space after the colon.
- Any personal data (names, emails, phone numbers, addresses, customer data). Nothing redacts PII.
- Pasted file contents such as `credentials.json` or `.env` text with no secret-looking key names. The env-file rule only applies to a tool's `file_path`, never to a prompt.
- Pasted JSON with secret keys, encoded secrets and secrets split across lines.

In the console the prompt is a `model` step named `user_prompt` with 0 tokens and 0.0 s latency, shown as a "Prompt" row, not with the model icon. It is not a model call. The Steps card counts it and notes how many prompts there are, and it adds nothing to Tokens or Duration.

### Reliability

- The hook always exits 0 and prints nothing, even on bad input or when the console is down, so it never blocks Claude Code.
- If the console has forgotten the cached run (for example after an API restart), the hook creates a new run, updates the cache and retries the event once. Any other failure is ignored.
- The run id is cached in `arc-claude-<uid>/<session>.id` under the temp dir. The directory is created with mode 0700 and refused if it is a symlink or not yours. Files are written with mode 0600 through a temp file and `os.replace`, and symlinks are never followed.
- `UserPromptSubmit` stdout would be added to Claude's context, so that hook prints nothing. It delays the prompt by the existing timeouts. With a cached run and a hung console that is one 5 s POST (plus one 5 s retry after a 404). With no cached run it is up to two 2 s git calls and a 5 s run-creation POST, then the 5 s event POST.
- `latency_ms` is always 0 because the PostToolUse payload carries no timing data.
- `Stop` and `PostToolUseFailure` are not handled. `Stop` fires after every reply, so it does not end the run.

Test the hooks against a stub API (standard library only):

```bash
python3 -m unittest discover -s integrations/claude-code -p 'test_*.py' -v
# or one file:
python3 integrations/claude-code/test_post_tool_use.py
python3 integrations/claude-code/test_redact.py
python3 integrations/claude-code/test_session_start.py
python3 integrations/claude-code/test_session_end.py
python3 integrations/claude-code/test_user_prompt_submit.py
```

## OpenTelemetry (roadmap step 5)

Claude Code can export events and traces over OpenTelemetry. The plan is an OTLP receiver in front of the API that maps sessions to runs and tool spans to steps, so the hook becomes optional. See Anthropic's [monitoring docs](https://code.claude.com/docs/en/monitoring-usage).

## Codex

Codex supports lifecycle hooks (`hooks.json`) and OpenTelemetry export, configured in `~/.codex/config.toml`. The same two routes apply. See OpenAI's [advanced configuration docs](https://developers.openai.com/codex/config-advanced).
