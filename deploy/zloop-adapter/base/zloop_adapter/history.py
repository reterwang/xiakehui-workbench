import hashlib
import re
from datetime import datetime, timedelta

from .commands import _SESSION_ID, _arguments, _text


HISTORY_ROUTES = {
    "/v1/history/list": "history_list",
    "/v1/history/resolve": "history_resolve",
    "/v1/history/messages": "history_messages",
}
PAGE_SIZE = 10
MESSAGE_PAGE_SIZE = 25
MAX_OFFSET = 20000
_HANDLE = re.compile(r"[A-Za-z0-9_-]{43}\Z")
_TIMESTAMP = re.compile(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)\Z", re.ASCII)


def timestamp(value):
    if type(value) is not str or not _TIMESTAMP.fullmatch(value):
        raise ValueError("Expected an RFC3339 timestamp")
    return datetime.fromisoformat(value)


def list_command(arguments):
    _arguments(arguments, {"from", "to", "keyword", "cursor"})
    start, end = timestamp(arguments.get("from")), timestamp(arguments.get("to"))
    if not timedelta(0) < end - start <= timedelta(days=90):
        raise ValueError("Invalid history date range")
    keyword, cursor = arguments.get("keyword", ""), arguments.get("cursor", "")
    if keyword != "":
        _text(keyword, "keyword", 100)
    if cursor != "":
        _text(cursor, "cursor", 2048)
    command = ("chat", "remote", "search" if keyword else "list", "--format", "json",
               "--limit", str(PAGE_SIZE), "--from", arguments["from"], "--to", arguments["to"])
    if cursor:
        command += ("--cursor=" + cursor,)
    if keyword:
        command += ("--", keyword)
    return command


def selection(arguments, *, read=False):
    _arguments(arguments, {"handle", "offset"} if read else {"handle"})
    handle = arguments.get("handle")
    if type(handle) is not str or not _HANDLE.fullmatch(handle):
        raise ValueError("Invalid history selection")
    offset = arguments.get("offset", 0)
    if type(offset) is not int or not 0 <= offset <= MAX_OFFSET:
        raise ValueError("Invalid history offset")
    return handle, offset


def messages_command(upstream_id, offset):
    if type(upstream_id) is not str or not _SESSION_ID.fullmatch(upstream_id):
        raise ValueError("Invalid upstream session ID")
    return ("chat", "remote", "messages", upstream_id, "--format", "json",
            "--limit", str(MESSAGE_PAGE_SIZE), "--offset", str(offset))


def candidates(data, account):
    if type(data) is not dict or "next_cursor" not in data:
        raise ValueError("Unexpected history list response")
    rows, cursor = data.get("results"), data["next_cursor"]
    if cursor not in ("", None):
        _text(cursor, "next_cursor", 2048)
    if rows is None and data.get("count") == 0:
        rows = []
    if type(rows) is not list or len(rows) > PAGE_SIZE:
        raise ValueError("Unexpected history list page")
    items, seen = [], set()
    for row in rows:
        if type(row) is not dict:
            raise ValueError("Unexpected history list item")
        identifier = row.get("id")
        title = row.get("title") or ""
        source = row.get("source", row.get("type", ""))
        if (type(identifier) is not str or not _SESSION_ID.fullmatch(identifier) or identifier in seen
                or type(title) is not str or type(source) is not str):
            raise ValueError("Unexpected history list fields")
        timestamp(row.get("updated_at"))
        seen.add(identifier)
        origin = hashlib.sha256(f"{account}\0{identifier}".encode()).hexdigest()
        items.append((identifier, {"origin": origin, "title": title[:255], "source": source[:50],
                                   "updated_at": row["updated_at"]}))
    return items, cursor or ""


def messages(data, upstream_id, offset):
    if type(data) is not dict or data.get("session_id") != upstream_id or "next_offset" not in data:
        raise ValueError("Unexpected history transcript response")
    rows, next_offset = data.get("messages"), data["next_offset"]
    if rows is None and data.get("count") == 0:
        rows = []
    if type(rows) is not list or len(rows) > MESSAGE_PAGE_SIZE:
        raise ValueError("Unexpected history transcript page")
    if next_offset is not None and (type(next_offset) is not int or not offset < next_offset <= MAX_OFFSET):
        raise ValueError("Invalid next history offset")
    visible = []
    for row in rows:
        if type(row) is not dict or type(row.get("role")) is not str:
            raise ValueError("Unexpected transcript message")
        if row["role"] not in {"user", "assistant"}:
            continue
        content = row.get("content")
        if type(content) is not str:
            raise ValueError("Unexpected transcript message content")
        if not content.strip():
            continue
        timestamp(row.get("created_at"))
        visible.append({"role": row["role"], "content": content, "created_at": row["created_at"]})
    return {"messages": visible, "next_offset": next_offset}
