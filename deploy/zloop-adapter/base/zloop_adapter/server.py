import json
from contextlib import asynccontextmanager

from mcp import types
from mcp.server.lowlevel.server import Server
from mcp.server.streamable_http_manager import StreamableHTTPSessionManager
from mcp.server.transport_security import TransportSecuritySettings
from starlette.applications import Starlette
from starlette.requests import Request
from starlette.responses import JSONResponse
from starlette.routing import Route

from .config import Config
from .history import HISTORY_ROUTES
from .skill_import import SKILL_ROUTES
from .runner import _strict_json
from .security import RequestVerifier, SecurityError
from .service import AdapterService, ServiceError


def _schema(properties: dict | None = None, required: list | None = None) -> dict:
    return {"type": "object", "properties": properties or {}, "required": required or [], "additionalProperties": False}


TOOLS = [
    types.Tool(
        name="zloop_connection_status",
        description="Read this user's local zloop connection status without making upstream calls.",
        inputSchema=_schema(),
    ),
    types.Tool(
        name="zloop_list_my_pending_approvals",
        description="Read up to five of the authorized user's pending zflow approvals. No approval action is performed.",
        inputSchema=_schema({
            "page_num": {"type": "integer", "minimum": 1, "maximum": 100, "default": 1},
            "page_size": {"type": "integer", "minimum": 1, "maximum": 5, "default": 5},
        }),
    ),
    types.Tool(
        name="zloop_list_my_businesses",
        description="List business metadata available to the authorized user.",
        inputSchema=_schema(),
    ),
    types.Tool(
        name="zloop_list_my_skills",
        description="List the authorized user's skill metadata. This does not execute skills.",
        inputSchema=_schema({
            "keyword": {"type": "string", "maxLength": 100},
            "limit": {"type": "integer", "minimum": 1, "maximum": 5, "default": 5},
        }),
    ),
    types.Tool(
        name="zloop_list_my_sessions",
        description="List up to five of this user's recent sessions and short-lived opaque handles for explicit reads.",
        inputSchema=_schema({
            "since_days": {"type": "integer", "minimum": 1, "maximum": 7, "default": 7},
            "limit": {"type": "integer", "minimum": 1, "maximum": 5, "default": 5},
        }),
    ),
    types.Tool(
        name="zloop_read_my_session",
        description="Read at most two turns from a session explicitly selected using this user's current workspace handle.",
        inputSchema=_schema({
            "session_handle": {"type": "string", "minLength": 1, "maxLength": 256},
            "cursor": {"type": ["string", "null"], "enum": ["", None]},
        }, ["session_handle"]),
    ),
]


def _response(data: dict, status: int = 200) -> JSONResponse:
    return JSONResponse(data, status_code=status, headers={"Cache-Control": "no-store", "Pragma": "no-cache"})


class RequestAuthentication:
    def __init__(self, app, config: Config, service: AdapterService):
        self.app = app
        self.config = config
        self.service = service
        self.verifier = RequestVerifier(
            config.public_keys, config.issuer, config.audience, config.connector_id,
            service.store.consume_nonce,
        )

    def _host_allowed(self, host: str) -> bool:
        host = host.lower()
        for allowed in self.config.allowed_hosts:
            allowed = allowed.lower()
            if allowed.endswith(":*"):
                base = allowed[:-2]
                if host == base or (host.startswith(base + ":") and host[len(base) + 1:].isdigit()):
                    return True
            elif host == allowed:
                return True
        return False

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return
        try:
            headers: dict[bytes, list[bytes]] = {}
            for name, value in scope.get("headers", []):
                headers.setdefault(name.lower(), []).append(value)
            host_values = headers.get(b"host", [])
            if len(host_values) != 1 or not self._host_allowed(host_values[0].decode("ascii")):
                raise ServiceError("INVALID_HOST", "The request host is not allowed.", 421)
            origins = headers.get(b"origin", [])
            if len(origins) > 1 or (origins and origins[0].decode("ascii") not in self.config.allowed_origins):
                raise ServiceError("INVALID_ORIGIN", "The request origin is not allowed.", 403)
            if scope.get("query_string"):
                raise ServiceError("INVALID_REQUEST", "Query parameters are not supported.")
            path = scope["path"]
            if path == "/healthz" and scope["method"] == "GET":
                await self.app(scope, receive, send)
                return
            if path != "/mcp" and not path.startswith("/v1/"):
                raise ServiceError("NOT_FOUND", "The endpoint was not found.", 404)
            authorization = headers.get(b"authorization", [])
            if len(authorization) != 1 or not authorization[0].startswith(b"Bearer "):
                raise SecurityError("INVALID_TOKEN", "A signed platform request is required.")
            if headers.get(b"content-encoding"):
                raise ServiceError("INVALID_REQUEST", "Encoded request bodies are not supported.")
            chunks = []
            total = 0
            while True:
                message = await receive()
                if message["type"] == "http.disconnect":
                    return
                chunk = message.get("body", b"")
                total += len(chunk)
                if total > self.config.max_body_bytes:
                    raise ServiceError("REQUEST_TOO_LARGE", "The request exceeds the size limit.", 413)
                chunks.append(chunk)
                if not message.get("more_body", False):
                    break
            body = b"".join(chunks)
            actor = self.verifier.verify(
                authorization[0][7:].decode("ascii"), scope["method"], path, body,
            )
            accepts_body = path in HISTORY_ROUTES or path in SKILL_ROUTES
            self.service.policy(actor, require_enabled=path == "/mcp" or accepts_body)
            if path.startswith("/v1/") and not accepts_body and scope["method"] == "POST" and body not in {b"", b"{}"}:
                raise ServiceError("INVALID_ARGUMENTS", "Control endpoints do not accept user-supplied fields.")
            scope.setdefault("state", {})["actor"] = actor
        except (SecurityError, ServiceError) as error:
            await _response({"error": {"code": error.code, "message": error.message}}, error.http_status)(scope, receive, send)
            return
        except (UnicodeError, ValueError):
            await _response({"error": {"code": "INVALID_REQUEST", "message": "The request is invalid."}}, 400)(scope, receive, send)
            return
        first_read = True

        async def replay_body():
            nonlocal first_read
            if first_read:
                first_read = False
                return {"type": "http.request", "body": body, "more_body": False}
            return await receive()

        async def private_response(message):
            if message["type"] == "http.response.start":
                message = dict(message)
                response_headers = [
                    (name, value) for name, value in message.get("headers", [])
                    if name.lower() not in {b"cache-control", b"pragma"}
                ]
                message["headers"] = response_headers + [(b"cache-control", b"no-store"), (b"pragma", b"no-cache")]
            await send(message)

        await self.app(scope, replay_body, private_response)


class McpEndpoint:
    def __init__(self, manager: StreamableHTTPSessionManager):
        self.manager = manager

    async def __call__(self, scope, receive, send):
        await self.manager.handle_request(scope, receive, send)


def create_app(config: Config, service: AdapterService | None = None):
    service = service or AdapterService(config)
    mcp_server = Server("weknora-zloop-adapter", version="0.1.0")

    @mcp_server.list_tools()
    async def list_tools():
        actor = mcp_server.request_context.request.scope["state"]["actor"]
        permitted = service.allowed_tools(actor)
        return [tool for tool in TOOLS if tool.name in permitted]

    @mcp_server.call_tool(validate_input=False)
    async def call_tool(name: str, arguments: dict):
        actor = mcp_server.request_context.request.scope["state"]["actor"]
        result = await service.call_tool(actor, name, arguments)
        return types.CallToolResult(
            content=[types.TextContent(type="text", text=json.dumps(result, ensure_ascii=False))],
            structuredContent=result,
            isError=result["is_error"],
        )

    manager = StreamableHTTPSessionManager(
        app=mcp_server,
        json_response=True,
        stateless=True,
        security_settings=TransportSecuritySettings(
            enable_dns_rebinding_protection=True,
            allowed_hosts=list(config.allowed_hosts),
            allowed_origins=list(config.allowed_origins),
        ),
    )

    @asynccontextmanager
    async def lifespan(app):
        async with manager.run():
            try:
                yield
            finally:
                await service.close()

    async def health(request: Request):
        return _response({"status": "ok", "execution_mode": config.execution_mode, "upstream_checked": False})

    async def control(request: Request):
        actor = request.state.actor
        try:
            if actor.operation == "status":
                data = service.status(actor)
            elif actor.operation == "binding_start":
                data = await service.start_binding(actor)
            elif actor.operation == "binding_status":
                data = service.attempt_status(actor, request.path_params["attempt_id"])
            elif actor.operation == "binding_revoke":
                data = await service.revoke(actor)
            elif actor.operation == "connection_check":
                data = await service.check_connection(actor)
            elif actor.operation in (*HISTORY_ROUTES.values(), *SKILL_ROUTES.values()):
                try:
                    arguments = _strict_json((await request.body()).decode("utf-8"))
                except (UnicodeError, ValueError, RecursionError):
                    raise ServiceError("INVALID_ARGUMENTS", "The import arguments are invalid.") from None
                data = await (service.history(actor, arguments) if actor.operation in HISTORY_ROUTES.values()
                              else service.skills(actor, arguments))
            else:
                raise ServiceError("FORBIDDEN", "The operation is not allowed.", 403)
            return _response({"data": data})
        except ServiceError as error:
            return _response({"error": {"code": error.code, "message": error.message}}, error.http_status)
        except Exception:
            return _response({"error": {"code": "INTERNAL_ERROR", "message": "The operation could not be completed."}}, 500)

    application = Starlette(
        lifespan=lifespan,
        routes=[
            Route("/healthz", health, methods=["GET"]),
            Route("/mcp", McpEndpoint(manager), methods=["POST"]),
            Route("/v1/me", control, methods=["GET"]),
            Route("/v1/binding-attempts", control, methods=["POST"]),
            Route("/v1/binding-attempts/{attempt_id}", control, methods=["GET"]),
            Route("/v1/binding", control, methods=["DELETE"]),
            Route("/v1/check-connection", control, methods=["POST"]),
            *(Route(path, control, methods=["POST"]) for path in HISTORY_ROUTES),
            *(Route(path, control, methods=["POST"]) for path in SKILL_ROUTES),
        ],
    )
    application.state.service = service
    return RequestAuthentication(application, config, service)
