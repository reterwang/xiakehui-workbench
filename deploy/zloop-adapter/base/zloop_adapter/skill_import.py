import hashlib
import json
import re
import stat
import unicodedata
import zipfile
from io import BytesIO

from .commands import _arguments, _text
from .history import selection


SKILL_ROUTES = {
    "/v1/skills/list": "skill_list",
    "/v1/skills/resolve": "skill_resolve",
    "/v1/skills/archive": "skill_archive",
}
PAGE_SIZE = 10
MAX_PAGE = 100
MAX_BUNDLE_BYTES = 32 << 20
MAX_BUNDLE_FILES = 1024
# Keep in sync with the Go importer and allow for ZIP headers and paths.
MAX_ARCHIVE_BYTES = 37 << 20
_PUBLIC_ID = re.compile(r"[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}\Z", re.IGNORECASE | re.ASCII)
_VERSION_ID = re.compile(r"(?:[a-f0-9]{32}|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})\Z",
                         re.IGNORECASE | re.ASCII)


def list_command(arguments):
    _arguments(arguments, {"page", "keyword"})
    page, keyword = arguments.get("page"), arguments.get("keyword", "")
    if type(page) is not int or not 1 <= page <= MAX_PAGE:
        raise ValueError("Invalid skill page")
    params = {"page": page, "page_size": PAGE_SIZE}
    if keyword:
        params["keyword"] = _text(keyword, "keyword", 100)
    elif type(keyword) is not str:
        raise ValueError("Invalid skill keyword")
    scope = "visible" if keyword else "mine"
    return ("api", "GET", f"/gw/skill-forge/skills/{scope}", "--params",
            json.dumps(params, ensure_ascii=False), "--format", "json")


def shared_list_command(page):
    return ("skill-forge", "skills", "--scope", "shared", "--page", str(page),
            "--page-size", str(PAGE_SIZE), "--format", "json")


def shared_list_page(payload):
    if type(payload) is not dict or type(payload.get("meta")) is not dict:
        raise ValueError("Unexpected shared skill list")
    return {"code": 0, "data": {**payload["meta"], "items": payload.get("skills")}}


def reference_list_command(keyword):
    return ("chat", "remote", "skills", "--keyword", _text(keyword, "skill name", 255),
            "--limit", "50", "--format", "json")


def reference_detail_command(public_id):
    if not reference_identity(public_id):
        raise ValueError("Invalid remote skill identity")
    return ("api", "GET", "/gw/skill-forge/skills/detail", "--params",
            json.dumps({"skill_id": public_id}), "--format", "json")


def reference_name(envelope, public_id):
    if type(envelope) is not dict or envelope.get("code") != 0 or type(envelope.get("data")) is not dict:
        raise ValueError("Unexpected remote skill detail")
    data = envelope["data"]
    if data.get("status") != "active" or str(data.get("public_id", "")).lower() != public_id.lower():
        return None
    return _text(data.get("name"), "skill name", 255)


def fetch_command(public_id, version_id, output):
    if (type(public_id) is not str or not _PUBLIC_ID.fullmatch(public_id)
            or type(version_id) is not str or not _VERSION_ID.fullmatch(version_id)):
        raise ValueError("Invalid skill or version identity")
    return ("skill-forge", "fetch", public_id, "--version-id", version_id, "--output", str(output))


def candidates(envelope, account, page, source_hint="mine"):
    if type(envelope) is not dict or type(envelope.get("code")) is not int or envelope["code"] != 0:
        raise ValueError("Unexpected skill list envelope")
    data = envelope.get("data")
    if type(data) is not dict or data.get("page") != page or data.get("page_size") != PAGE_SIZE:
        raise ValueError("Unexpected skill list page")
    total, rows = data.get("total"), data.get("items")
    if rows is None and total == 0:
        rows = []
    if type(total) is not int or total < 0 or type(rows) is not list or len(rows) > PAGE_SIZE:
        raise ValueError("Unexpected skill list items")
    items, seen = [], set()
    for row in rows:
        if type(row) is not dict or type(row.get("status")) is not str:
            raise ValueError("Unexpected skill list entry")
        if row["status"] != "active":
            continue
        source = source_hint if source_hint is not None else row.get("source")
        if source not in {"mine", "shared", "plaza"}:
            raise ValueError("Unexpected skill source")
        identifier, version_id = row.get("public_id"), row.get("current_version_id")
        version = row.get("current_version_number")
        if (type(identifier) is not str or not _PUBLIC_ID.fullmatch(identifier)
                or type(version_id) is not str or not _VERSION_ID.fullmatch(version_id)
                or type(version) is not int or not 0 < version < 2**31):
            raise ValueError("Unexpected skill identity or version")
        if identifier.lower() in seen:
            continue
        name = _text(row.get("name"), "name", 255)
        description = row.get("description")
        if description is None:
            description = ""
        if type(description) is not str or "\0" in description:
            raise ValueError("Unexpected skill description")
        description.encode("utf-8")
        seen.add(identifier.lower())
        origin = hashlib.sha256(f"skill-forge\0{account}\0{identifier.lower()}".encode()).hexdigest()
        items.append((identifier, version_id, {"origin": origin, "name": name,
                                                "description": description[:1024], "version": version,
                                                "source": source}))
    next_page = page + 1 if page < MAX_PAGE and page * PAGE_SIZE < total else 0
    return items, next_page


def reference_identity(public_id):
    return type(public_id) is str and _PUBLIC_ID.fullmatch(public_id) is not None


def has_reference(payload, public_id):
    if type(payload) is not dict or type(payload.get("skills")) is not list:
        raise ValueError("Unexpected remote skill list")
    return any(type(row) is dict and row.get("status") == "active"
               and isinstance(row.get("public_id"), str) and row["public_id"].lower() == public_id.lower()
               for row in payload["skills"])


def selected_references(references):
    if type(references) is not list or len(references) > 50:
        raise ValueError("Invalid remote skill references")
    ids = []
    for row in references:
        if (type(row) is not dict or not reference_identity(row.get("publicId"))
                or any(key != "publicId" and key.casefold() == "publicid" for key in row)):
            raise ValueError("Invalid remote skill reference identity")
        ids.append(row["publicId"].lower())
    return dict.fromkeys(ids)


def package_archive(directory):
    if not directory.is_dir() or directory.is_symlink() or directory.is_junction():
        raise ValueError("Skill package was not downloaded into a regular directory")
    remaining, files = MAX_BUNDLE_BYTES, 0
    seen = set()
    output = BytesIO()
    pending = [directory]
    with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        while pending:
            for file in pending.pop().iterdir():
                name = file.relative_to(directory).as_posix()
                canonical = unicodedata.normalize("NFC", name).casefold()
                if (len(name) > 512 or canonical in seen or "\\" in name or ":" in name
                        or any(unicodedata.category(char) == "Cc" for char in name)
                        or file.name.lower() in {".git", ".env", ".zloop"}
                        or file.name.lower().startswith(".env.")):
                    raise ValueError("Unsupported skill package path")
                seen.add(canonical)
                if len(seen) > MAX_BUNDLE_FILES * 2:
                    raise ValueError("Too many skill package entries")
                metadata = file.lstat()
                if stat.S_ISDIR(metadata.st_mode) and not file.is_junction():
                    pending.append(file)
                    continue
                if not stat.S_ISREG(metadata.st_mode) or metadata.st_nlink != 1:
                    raise ValueError("Only regular skill package files are allowed")
                files += 1
                if files > MAX_BUNDLE_FILES or metadata.st_size > remaining:
                    raise ValueError("Skill package exceeds the import limits")
                with file.open("rb") as stream:
                    content = stream.read(metadata.st_size + 1)
                if len(content) != metadata.st_size:
                    raise ValueError("Skill package exceeds the import limits")
                remaining -= len(content)
                archive.writestr(name, content)
    if "SKILL.md" not in archive.namelist():
        raise ValueError("Skill package is missing SKILL.md")
    if output.tell() > MAX_ARCHIVE_BYTES:
        raise ValueError("Skill package exceeds the import limits")
    return output.getvalue()


def skill_handle(arguments):
    return selection(arguments)[0]
