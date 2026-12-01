import re
import subprocess
import tempfile
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from urllib.parse import unquote, urlsplit

from mcp import types


MAINTENANCE = frozenset({"auth", "config", "doctor", "update", "version", "help", "completion"})
TOKEN = re.compile(r"[+a-z0-9][a-z0-9-]*\Z")
COMMANDS = re.compile(r"^(?:可用命令|Available Commands):\n((?: +\S[^\n]*\n)+)", re.M)
FLAGS = re.compile(r"^ *(?:-\w, +)?--([a-zA-Z][\w-]*)(?: ([a-zA-Z][a-zA-Z0-9]*))? {2,}(\S.*)$", re.M)
USAGE = re.compile(r"^(?:用法|Usage):\n((?: +\S[^\n]*\n)+)", re.M)
POSITIONAL = re.compile(r"<[^>]+>|\[[^\]]+\]")
FILE_FLAGS = frozenset({"attachment", "fixture-dir", "output", "output-dir", "skill-path", "transcript", "workspace-root"})
PRIVATE_HEADERS = re.compile(r"(?i)^(?:authorization|proxy-authorization|cookie|host|x-hub-jwt|x-api-key|x-run-token)$")
PATH_TRAVERSAL = re.compile(r"(?:^|[/\\=\"'@:])\.\.(?:[/\\]|$)")
ARRAY_TYPES = {"ints", "strings", "stringArray", "stringSlice"}
DESTRUCTIVE = {"abort", "cancel", "cleanup", "delete", "reject", "remove", "revocation", "revoke", "rollback"}
AGENT_SESSION_KEY = "agent-session-key"


@dataclass(frozen=True)
class Flag:
    kind: str
    description: str

    def schema(self):
        kind = {"bool": "boolean", "int": "integer", "int64": "integer"}.get(self.kind, "string")
        schema = {"type": kind, "description": self.description}
        if self.kind in ARRAY_TYPES:
            schema.update(type="array", items={"type": "integer" if self.kind == "ints" else "string"})
        return schema


@dataclass(frozen=True)
class Command:
    path: tuple[str, ...]
    description: str
    usage: str
    flags: dict[str, Flag]

    @property
    def name(self):
        return "zloop_" + "_".join(part.lstrip("+").replace("-", "_") for part in self.path)

    @property
    def session_bound(self):
        return self.path[:1] == ("chat",) and AGENT_SESSION_KEY in self.flags

    def tool(self):
        query = self.description.startswith(("查询", "列出", "读取", "查看", "Read ", "List "))
        destructive = any(DESTRUCTIVE.intersection(part.lstrip("+").split("-")) for part in self.path)
        properties = {
            "flags": {"type": "object", "additionalProperties": False, "properties": {
                name: flag.schema() for name, flag in self.flags.items()
                if not (self.session_bound and name == AGENT_SESSION_KEY)
            }},
            "files": {"type": "object", "description": "Stage files by relative path; values are base64. Files persist across calls in this personal binding/workspace. Sandbox /workspace paths are not adapter paths.",
                      "additionalProperties": {"type": "string"}},
            "read_files": {"type": "array", "description": "Return workspace files by relative path as base64.",
                           "items": {"type": "string"}},
            "stdin": {"type": "string", "description": "UTF-8 input for commands that support reading from stdin."},
        }
        if self.positionals() or self.path == ("caps", "skill", "trial", "exec"):
            properties["positionals"] = {"type": "array", "items": {"type": "string"}, "description": self.usage}
        return types.Tool(
            name=self.name,
            description=f"zloop {' '.join(self.path)} — {self.description}",
            inputSchema={"type": "object", "properties": properties, "additionalProperties": False},
            annotations=types.ToolAnnotations(readOnlyHint=query and not destructive, destructiveHint=destructive),
        )

    def positionals(self):
        arguments = self.usage.removeprefix("zloop " + " ".join(self.path)).strip()
        return POSITIONAL.findall(arguments.removesuffix("[flags]"))


def discover(executable):
    with tempfile.TemporaryDirectory(prefix="zloop-help-") as directory, ThreadPoolExecutor(max_workers=8) as pool:
        environment = {
            "PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": directory, "XDG_CONFIG_HOME": directory,
            "TMPDIR": directory, "LANG": "C.UTF-8", "ZLOOP_NO_COLOR": "1", "ZLOOP_NO_UPDATE_NOTICE": "1",
        }

        def read(path):
            return subprocess.run([str(executable), *path, "--help"], cwd=directory, env=environment,
                                  capture_output=True, text=True, encoding="utf-8", timeout=12, check=True).stdout

        result = {}
        pending = [()]
        while pending:
            following = []
            for path, text in zip(pending, pool.map(read, pending), strict=True):
                children = COMMANDS.search(text)
                if children:
                    for line in children[1].splitlines():
                        child = line.split()[0]
                        if not TOKEN.fullmatch(child):
                            raise ValueError("Unrecognized CLI command in help")
                        if path or child not in MAINTENANCE:
                            following.append((*path, child))
                usage_block = USAGE.search(text)
                usages = [line.strip() for line in usage_block[1].splitlines()] if usage_block else []
                usable = next((line for line in usages if not line.endswith(("[子命令]", "[command]"))), "")
                if not path or (children and not usable):
                    continue
                if not usable or not usable.startswith("zloop " + " ".join(path)):
                    raise ValueError(f"Unrecognized CLI usage for {path}")
                locals_only = re.split(r"\n(?:全局 Flags|Global Flags|Inherited Flags):", text, maxsplit=1)[0]
                flags_section = re.split(r"\n(?:Flags|选项):\n", locals_only, maxsplit=1)
                flags = {
                    name: Flag(kind or "bool", description)
                    for name, kind, description in FLAGS.findall(flags_section[-1])
                    if len(flags_section) > 1 and name not in {"help", "env", "profile", "version"}
                }
                summary = text.lstrip().splitlines()[0]
                command = Command(path, summary, usable, flags)
                if command.name in result or len(command.name) > 128:
                    raise ValueError(f"Conflicting Zloop tool name for {path}")
                result[command.name] = command
            pending = following
        if not result or "zloop_oa_approval_pending" not in result:
            raise ValueError("The Zloop CLI directory is incomplete")
        return dict(sorted(result.items()))


def private_path(value, work):
    if type(value) is not str or not re.fullmatch(r"[\w./ -]{1,512}", value):
        raise ValueError("A relative workspace file path is required")
    if value.startswith("/"):
        raise ValueError("Use a relative Zloop workspace path; sandbox /workspace paths must first be copied with workspace_files")
    if value == ".":
        return work
    parts = value.split("/")
    if any(part in {"", ".", "..", ".git"} for part in parts):
        raise ValueError("Workspace paths cannot contain traversal or Git metadata")
    candidate = work.joinpath(*parts)
    if not candidate.resolve().is_relative_to(work) or any(
        parent.is_symlink() for parent in (candidate, *candidate.parents) if parent != work
    ):
        raise ValueError("Workspace paths cannot contain links")
    return candidate


def api_path(value):
    parsed = urlsplit(unquote(value))
    if not value.startswith("/") or value.startswith("//") or parsed.netloc or parsed.scheme or parsed.fragment or "\\" in parsed.path:
        raise ValueError("An API Hub relative request path is required")
    segments = set(parsed.path.lower().split("/"))
    if segments & {"..", ".", "cli-auth", "oauth", "oauth2", "token", "tokens"}:
        raise ValueError("The API path is outside the business command surface")


def text_value(value):
    if type(value) is not str or len(value) > 65536 or "\0" in value or PATH_TRAVERSAL.search(value):
        raise ValueError("Invalid command argument")
    return value


def value_for_flag(command, name, value, work):
    value = text_value(value)
    if name == "header" and (":" not in value or PRIVATE_HEADERS.fullmatch(value.split(":", 1)[0].strip())):
        raise ValueError("Only business headers are accepted")
    if name == "endpoint" and command.path[:2] == ("caps", "api-hub"):
        api_path(value)
    if name == "form" and "=@" in value:
        label, spec = value.split("=@", 1)
        file, separator, content_type = spec.rpartition(";type=")
        if not separator:
            file, content_type = spec, ""
        return f"{label}=@{private_path(file, work)}{separator}{content_type}"
    description = command.flags.get(name, Flag("", "")).description
    file_reference = any(marker in description for marker in ("@file", "@path", "@文件"))
    if value.startswith("@"):
        if file_reference or command.path == ("caps", "skill", "trial", "exec"):
            return "@" + str(private_path(value[1:], work))
        if value[1:].startswith(("/", "\\")):
            raise ValueError("A file reference must stay in the workspace")
    if value == "-" and file_reference:
        return value
    if command.path == ("caps", "search", "probe") and name in {"repo", "file"}:
        private_path(value, work)
        return value
    from_file = name == "from" and command.path[0] == "caps" and command.path != ("caps", "skill", "trial", "finish")
    if name in FILE_FLAGS or from_file:
        return str(private_path(value, work))
    return value


def scalar(value, kind):
    if kind == "bool" and type(value) is bool:
        return str(value).lower()
    if kind in {"int", "int64", "ints"} and type(value) is int and -(2**63) <= value < 2**63:
        return str(value)
    raise ValueError("The argument does not match the flag type")


def trial_arguments(command, values, work):
    if not values or values[0] not in {"api", "confirm", "reconcile-verified", "reconcile-heuristic"}:
        raise ValueError("A declared trial step type is required")
    kind = values[0]
    if kind == "api":
        if len(values) < 3 or values[1] not in {"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}:
            raise ValueError("A valid API method is required")
        api_path(values[2])
    first_flag = 3 if kind == "api" else 1
    decoded = values[:first_flag]
    boolean = {"confirm", "page-all"}
    options = {
        "api": {"data", "params", "form", "page-all"}, "confirm": {"fields"},
        "reconcile-verified": {"mutation-ref", "readback-ref", "note"},
        "reconcile-heuristic": {"mutation-ref", "risk-accepted", "note", "confirm"},
    }[kind]
    remaining = iter(values[first_flag:])
    for token in remaining:
        name, equal, value = token.removeprefix("--").partition("=")
        if not token.startswith("--") or name not in options:
            raise ValueError("Unsupported trial step option")
        if name in boolean and not equal:
            decoded.append(token)
        else:
            if not equal:
                value = next(remaining, None)
            decoded.append(f"--{name}={value_for_flag(command, name, value, work)}")
    return decoded


def argv(command, arguments, work, *, agent_session_key=None):
    if type(arguments) is not dict or set(arguments) - {"flags", "positionals", "files", "read_files", "stdin"}:
        raise ValueError("Invalid tool arguments")
    flags = arguments.get("flags", {})
    values = arguments.get("positionals", [])
    if type(flags) is not dict or set(flags) - command.flags.keys() or type(values) is not list or len(values) > 32:
        raise ValueError("Only documented flags and positional arguments are accepted")
    values = [text_value(value) for value in values]
    tokens = list(command.path)
    if command.session_bound:
        if AGENT_SESSION_KEY in flags or not agent_session_key:
            raise ValueError("The agent session key must be set by the adapter")
        tokens.append(f"--{AGENT_SESSION_KEY}={agent_session_key}")
    for name, value in flags.items():
        kind = command.flags[name].kind
        if kind in ARRAY_TYPES and (type(value) is not list or len(value) > 64):
            raise ValueError("A bounded array is required for a repeatable flag")
        for item in value if kind in ARRAY_TYPES else [value]:
            encoded = scalar(item, kind) if kind in {"int", "int64", "ints", "bool"} else value_for_flag(command, name, item, work)
            if kind in {"strings", "stringSlice"}:
                encoded = '"' + encoded.replace('"', '""') + '"'
            tokens.append(f"--{name}={encoded}")
    if "format" not in flags and "format" in command.flags and re.search(r"(?<![a-z])json(?![a-z])", command.flags["format"].description, re.I):
        tokens.append("--format=json")
    if "json" not in flags and command.flags.get("json", Flag("", "")).kind == "bool":
        tokens.append("--json=true")
    if command.path == ("caps", "skill", "trial", "exec"):
        return (*tokens, "--", *trial_arguments(command, values, work))
    slots = command.positionals()
    if len(values) > len(slots) or len(values) < sum(slot.startswith("<") for slot in slots):
        raise ValueError("The positional arguments do not match the command usage")
    if command.path == ("api",):
        if values[0] not in {"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}:
            raise ValueError("A valid API method is required")
        api_path(values[1])
    for index, slot in enumerate(slots[:len(values)]):
        if slot in {"<file>", "<package-dir>"}:
            values[index] = str(private_path(values[index], work))
    return tuple([*tokens, "--", *values] if values else tokens)
