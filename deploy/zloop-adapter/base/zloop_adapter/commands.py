from __future__ import annotations

import re
from typing import Any


TOOL_NAMES = (
    "zloop_connection_status",
    "zloop_list_my_pending_approvals",
    "zloop_list_my_businesses",
    "zloop_list_my_skills",
    "zloop_list_my_sessions",
    "zloop_read_my_session",
)

_SESSION_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:-]{0,199}\Z")


def _arguments(arguments: dict[str, Any], allowed: set[str]) -> None:
    if type(arguments) is not dict or any(type(key) is not str for key in arguments):
        raise ValueError("Tool arguments must be an object with string keys.")
    if set(arguments) - allowed:
        raise ValueError("Unsupported tool argument.")


def _integer(
    arguments: dict[str, Any], name: str, default: int, maximum: int
) -> int:
    value = arguments.get(name, default)
    if type(value) is not int or not 1 <= value <= maximum:
        raise ValueError(f"{name} must be an integer between 1 and {maximum}.")
    return value


def _text(value: Any, name: str, maximum: int) -> str:
    if (
        type(value) is not str
        or not value.strip()
        or len(value) > maximum
        or any(
            ord(character) < 32
            or ord(character) == 127
            or 0xD800 <= ord(character) <= 0xDFFF
            for character in value
        )
    ):
        raise ValueError(f"{name} must be nonempty text of at most {maximum} characters.")
    return value


def build_command(
    tool: str,
    arguments: dict[str, Any],
    upstream_session_id: str | None = None,
) -> tuple[str, ...]:
    if type(tool) is not str or tool not in TOOL_NAMES:
        raise ValueError("Unsupported tool.")
    if tool != "zloop_read_my_session" and upstream_session_id is not None:
        raise ValueError("An upstream session is only valid for session reads.")

    if tool == "zloop_connection_status":
        _arguments(arguments, set())
        return ("user", "+current", "--no-cache")

    if tool == "zloop_list_my_pending_approvals":
        _arguments(arguments, {"page_num", "page_size"})
        page_num = _integer(arguments, "page_num", 1, 100)
        page_size = _integer(arguments, "page_size", 5, 5)
        return (
            "oa",
            "approval",
            "+pending",
            "--zflow-only",
            "--page-num",
            str(page_num),
            "--page-size",
            str(page_size),
        )

    if tool == "zloop_list_my_businesses":
        _arguments(arguments, set())
        return ("chat", "businesses", "--format", "json")

    if tool == "zloop_list_my_skills":
        _arguments(arguments, {"keyword", "limit"})
        limit = _integer(arguments, "limit", 5, 5)
        command = ("chat", "remote", "skills", "--format", "json", "--limit", str(limit))
        if "keyword" in arguments:
            keyword = _text(arguments["keyword"], "keyword", 100)
            command += ("--keyword", keyword)
        return command

    if tool == "zloop_list_my_sessions":
        _arguments(arguments, {"since_days", "limit"})
        since_days = _integer(arguments, "since_days", 7, 7)
        limit = _integer(arguments, "limit", 5, 5)
        return (
            "chat",
            "remote",
            "list",
            "--since",
            f"{since_days}d",
            "--limit",
            str(limit),
            "--format",
            "json",
        )

    _arguments(arguments, {"session_handle", "cursor"})
    _text(arguments.get("session_handle"), "session_handle", 256)
    if arguments.get("cursor") not in (None, ""):
        raise ValueError("Session pagination is not supported by this adapter.")
    if (
        type(upstream_session_id) is not str
        or _SESSION_ID.fullmatch(upstream_session_id) is None
    ):
        raise ValueError("A server-resolved upstream session ID is required.")
    return (
        "chat",
        "remote",
        "messages",
        upstream_session_id,
        "--view",
        "brief",
        "--limit",
        "2",
        "--include-tools",
        "none",
        "--format",
        "json",
    )


def validate_command(command: tuple[str, ...]) -> None:
    if (
        type(command) is not tuple
        or not command
        or any(type(argument) is not str for argument in command)
    ):
        raise ValueError("A fixed command argument tuple is required.")

    if command in (
        build_command("zloop_connection_status", {}),
        build_command("zloop_list_my_businesses", {}),
    ):
        return

    try:
        if len(command) == 8 and command[:4] == (
            "oa", "approval", "+pending", "--zflow-only"
        ):
            rebuilt = build_command(
                "zloop_list_my_pending_approvals",
                {"page_num": int(command[5]), "page_size": int(command[7])},
            )
        elif len(command) in (7, 9) and command[:3] == ("chat", "remote", "skills"):
            arguments: dict[str, Any] = {"limit": int(command[6])}
            if len(command) == 9:
                arguments["keyword"] = command[8]
            rebuilt = build_command("zloop_list_my_skills", arguments)
        elif len(command) == 9 and command[:3] == ("chat", "remote", "list"):
            if not command[4].endswith("d"):
                raise ValueError("Invalid time window.")
            rebuilt = build_command(
                "zloop_list_my_sessions",
                {"since_days": int(command[4][:-1]), "limit": int(command[6])},
            )
        elif len(command) == 12 and command[:3] == ("chat", "remote", "messages"):
            rebuilt = build_command(
                "zloop_read_my_session",
                {"session_handle": "server-resolved"},
                upstream_session_id=command[3],
            )
        else:
            raise ValueError("Unsupported command.")
    except (ValueError, TypeError, IndexError) as error:
        raise ValueError("Unsupported command.") from error

    if command != rebuilt:
        raise ValueError("Command is outside the fixed command allowlist.")
