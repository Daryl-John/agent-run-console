"""Best-effort redaction and truncation of Claude Code tool input and output.

Used by post_tool_use.py when CONSOLE_LOG_IO=1. Standard library only, no network, no file I/O.
Patterns and limits are documented in integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import os
import re

LIMIT = 8192  # max characters of JSON per input or output
PRE_CAP = 65536  # max characters of a string that is scanned; the rest is dropped
REDACTED = "[REDACTED]"
ENV_REDACTED = "[REDACTED .env content]"

PATH_KEYS = ("file_path", "filePath")
SECRET_WORDS = ("TOKEN", "SECRET", "KEY", "PASSWORD", "PASSWD", "PASS", "PWD", "PW", "CREDENTIAL", "AUTH", "PRIVATE")

PEM = re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\Z)", re.DOTALL)
AUTH_HEADER = re.compile(r"(?i:authorization):[^\r\n\"']*")
OTHER_HEADER = re.compile(r"((?i:cookie|x-api-key|x-auth-token)):[^\r\n\"']*")
URL_USERINFO = re.compile(r"(?<![A-Za-z0-9+.-])([A-Za-z][A-Za-z0-9+.-]*://[^\s/:@]*:)[^\s/@]+@")
CURL_USER = re.compile(r"(?<![A-Za-z0-9_-])(-u[ \t]+|--user[ \t]+|--user=)['\"]?[^\s:'\"]*:\S*")
# Scan pairs: a head regex finds the key, the key name is checked in code, and a value regex then
# consumes the value. Matches never overlap, so runtime stays linear.
ASSIGN_KEY = re.compile(r"(?<![A-Za-z0-9_])([A-Za-z_][A-Za-z0-9_]*)(?:[ \t]*=[ \t]*|:(?=\S))")
FLAG_KEY = re.compile(r"(?<![A-Za-z0-9_-])--([A-Za-z0-9-]+)[ \t]+")
ASSIGN_VALUE = re.compile(r"\"(?:[^\"\\]|\\.)*\"?|'(?:[^'\\]|\\.)*'?|\S*")
TOKEN = re.compile(
    r"(?<![A-Za-z0-9])(?:"
    r"sk-[A-Za-z0-9_-]{20,}"  # also covers sk-ant-
    r"|sk_(?:live|test)_[A-Za-z0-9]{10,}"
    r"|gh[pousr]_[A-Za-z0-9]{20,}"
    r"|github_pat_[A-Za-z0-9_]{20,}"
    r"|xox[abpr]-[A-Za-z0-9-]{10,}"
    r"|AKIA[0-9A-Z]{16}(?![0-9A-Z])"
    r"|glpat-[A-Za-z0-9_-]{20,}"
    r"|AIza[A-Za-z0-9_-]{35}"
    r"|npm_[A-Za-z0-9]{20,}"
    r")"
    r"|(?<![A-Za-z0-9_-])eyJ[A-Za-z0-9_-]{5,4096}\.eyJ[A-Za-z0-9_-]{5,4096}\.[A-Za-z0-9_-]{0,4096}"  # JWT
)


def redact_pairs(s: str, head: re.Pattern, key_group: int, tail: re.Pattern) -> str:
    out: list[str] = []
    pos = 0  # start of text not yet copied
    scan = 0
    while True:
        m = head.search(s, scan)
        if m is None:
            break
        if any(w in m.group(key_group).upper() for w in SECRET_WORDS):
            value_end = tail.match(s, m.end()).end()
            out.append(s[pos:m.end()] + REDACTED)
            pos = scan = value_end
        else:
            scan = m.end()
    out.append(s[pos:])
    return "".join(out)


def redact_string(s: str) -> str:
    s = s[:PRE_CAP]
    s = PEM.sub("[REDACTED PRIVATE KEY]", s)
    s = AUTH_HEADER.sub(f"Authorization: {REDACTED}", s)
    s = OTHER_HEADER.sub(rf"\1: {REDACTED}", s)
    s = URL_USERINFO.sub(rf"\1{REDACTED}@", s)
    s = CURL_USER.sub(rf"\1{REDACTED}", s)
    s = redact_pairs(s, FLAG_KEY, 1, ASSIGN_VALUE)
    s = redact_pairs(s, ASSIGN_KEY, 1, ASSIGN_VALUE)
    return TOKEN.sub(REDACTED, s)


def walk(value: object, leaf) -> object:
    """Apply leaf to every string value of value; keys, paths and non-strings are kept."""
    if isinstance(value, str):
        return leaf(value)
    if isinstance(value, list):
        return [walk(v, leaf) for v in value]
    if isinstance(value, dict):
        return {k: v if k in PATH_KEYS and isinstance(v, str) else walk(v, leaf) for k, v in value.items()}
    return value


def is_env_file(tool_input: object) -> bool:
    if not isinstance(tool_input, dict) or not isinstance(tool_input.get("file_path"), str):
        return False
    base = os.path.basename(tool_input["file_path"])
    return base == ".env" or base == ".envrc" or base.startswith(".env.") or base.endswith(".env")


def truncate(value: object) -> object:
    text = json.dumps(value)
    if len(text) <= LIMIT:
        return value
    return f"{text[:LIMIT]}\n[truncated: {len(text)} chars, showing first {LIMIT}]"


def prepare(tool_input: object, tool_response: object) -> tuple[object, object]:
    """Redact, then truncate, the input and output of one tool call."""
    leaf = (lambda _: ENV_REDACTED) if is_env_file(tool_input) else redact_string
    return truncate(walk(tool_input, leaf)), truncate(walk(tool_response, leaf))
