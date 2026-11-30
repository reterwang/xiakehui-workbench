from __future__ import annotations

import hashlib
import hmac
import json
import math
import re
import time
import uuid
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any

import jwt

from .history import HISTORY_ROUTES
from .skill_import import SKILL_ROUTES


@dataclass(frozen=True)
class Actor:
    sub: str
    workspace_id: str
    connector_id: str
    request_id: str
    operation: str
    session_id: str | None = None
    tool_call_id: str | None = None
    binding_id: str | None = None
    binding_revision: int | None = None
    workspace_member: bool = False
    expected_sso_uid: str | None = None


class SecurityError(Exception):
    def __init__(self, code: str, message: str, http_status: int = 401):
        super().__init__(message)
        self.code = code
        self.message = message
        self.http_status = http_status


def _invalid_token() -> SecurityError:
    return SecurityError("INVALID_TOKEN", "The request identity token is invalid.")


def _claim_string(claims: dict[str, Any], field: str, limit: int = 256) -> str:
    value = claims.get(field)
    if not isinstance(value, str) or not value or len(value) > limit:
        raise _invalid_token()
    if value.strip() != value or any(ord(character) < 32 or ord(character) == 127 for character in value):
        raise _invalid_token()
    try:
        value.encode("utf-8")
    except UnicodeError:
        raise _invalid_token() from None
    return value


def _optional_string(claims: dict[str, Any], field: str) -> str | None:
    return _claim_string(claims, field) if field in claims else None


def _valid_request_target(method: str, path: str) -> bool:
    return (
        isinstance(method, str)
        and re.fullmatch(r"[A-Z]{1,16}", method) is not None
        and isinstance(path, str)
        and 0 < len(path) <= 2048
        and path.startswith("/")
        and "?" not in path
        and "#" not in path
        and not any(ord(character) < 33 or ord(character) == 127 for character in path)
    )


def _unique_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("Duplicate JSON field.")
        result[key] = value
    return result


def _reject_constant(value: str) -> Any:
    raise ValueError("Invalid JSON number.")


def _finite_float(value: str) -> float:
    result = float(value)
    if not math.isfinite(result):
        raise ValueError("Invalid JSON number.")
    return result


class RequestVerifier:
    def __init__(
        self,
        public_keys: dict[str, str],
        issuer: str,
        audience: str,
        connector_id: str,
        consume_nonce: Callable[[str, str, int], bool],
        max_ttl: int = 60,
        clock_skew: int = 10,
    ):
        if not isinstance(public_keys, dict) or not public_keys:
            raise ValueError("At least one trusted public key is required.")
        if any(
            not isinstance(key_id, str)
            or not key_id
            or len(key_id) > 128
            or not isinstance(public_key, str)
            or not public_key.strip()
            for key_id, public_key in public_keys.items()
        ):
            raise ValueError("Trusted public keys must have valid local key IDs.")
        if any(
            not isinstance(value, str) or not value or len(value) > 256
            for value in (issuer, audience, connector_id)
        ):
            raise ValueError("Issuer, audience, and connector must be configured.")
        if type(max_ttl) is not int or not 1 <= max_ttl <= 60:
            raise ValueError("Maximum token lifetime must be between 1 and 60 seconds.")
        if type(clock_skew) is not int or not 0 <= clock_skew <= 60:
            raise ValueError("Clock skew must be between 0 and 60 seconds.")
        if not callable(consume_nonce):
            raise ValueError("An atomic nonce consumer is required.")
        self._public_keys = dict(public_keys)
        self._issuer = issuer
        self._audience = audience
        self._connector_id = connector_id
        self._consume_nonce = consume_nonce
        self._max_ttl = max_ttl
        self._clock_skew = clock_skew

    def verify(self, token: str, method: str, path: str, body: bytes) -> Actor:
        if not isinstance(token, str) or not 0 < len(token) <= 32768:
            raise _invalid_token()
        if not isinstance(body, bytes) or not _valid_request_target(method, path):
            raise SecurityError("REQUEST_MISMATCH", "The signed request does not match this request.")
        try:
            header = jwt.get_unverified_header(token)
            key_id = header.get("kid")
            if (
                header.get("alg") != "RS256"
                or not isinstance(key_id, str)
                or key_id not in self._public_keys
                or any(field in header for field in ("jku", "jwk", "x5u", "crit", "b64"))
            ):
                raise _invalid_token()
            claims = jwt.decode(
                token,
                self._public_keys[key_id],
                algorithms=["RS256"],
                options={
                    "verify_aud": False,
                    "verify_iss": False,
                    "verify_exp": False,
                    "verify_iat": False,
                    "verify_nbf": False,
                    "verify_sub": False,
                    "verify_jti": False,
                },
            )
        except (jwt.PyJWTError, TypeError, ValueError, OverflowError, RecursionError):
            raise _invalid_token() from None
        if not isinstance(claims, dict):
            raise _invalid_token()
        if (
            _claim_string(claims, "iss") != self._issuer
            or _claim_string(claims, "aud") != self._audience
            or _claim_string(claims, "connector_id") != self._connector_id
            or _claim_string(claims, "principal_type", 32) != "web_user"
        ):
            raise _invalid_token()
        actor = self._read_actor(claims)
        issued_at = claims.get("iat")
        expires_at = claims.get("exp")
        if (
            type(issued_at) is not int
            or type(expires_at) is not int
            or issued_at < 0
            or expires_at > 2**63 - 1
            or not 0 < expires_at - issued_at <= self._max_ttl
        ):
            raise _invalid_token()
        current_time = time.time()
        if issued_at > current_time + self._clock_skew or expires_at <= current_time - self._clock_skew:
            raise _invalid_token()
        nonce = _claim_string(claims, "jti", 128)
        claimed_method = _claim_string(claims, "method", 16)
        claimed_path = _claim_string(claims, "path", 2048)
        body_hash = _claim_string(claims, "body_sha256", 64)
        if (
            claimed_method != method
            or claimed_path != path
            or re.fullmatch(r"[0-9a-f]{64}", body_hash) is None
            or not hmac.compare_digest(body_hash, hashlib.sha256(body).hexdigest())
        ):
            raise SecurityError("REQUEST_MISMATCH", "The signed request does not match this request.")
        self._validate_operation(actor, claims, method, path, body)
        if not self._consume_nonce(self._issuer, nonce, expires_at + self._clock_skew):
            raise SecurityError("REPLAY_DETECTED", "This request identity token has already been used.")
        return actor

    def _read_actor(self, claims: dict[str, Any]) -> Actor:
        if "workspace_member" in claims and claims["workspace_member"] is not True:
            raise _invalid_token()
        binding_id = _optional_string(claims, "binding_id")
        binding_revision = claims.get("binding_revision")
        if "binding_id" in claims or "binding_revision" in claims:
            if (
                binding_id is None
                or type(binding_revision) is not int
                or not 0 < binding_revision <= 2**63 - 1
            ):
                raise _invalid_token()
        return Actor(
            sub=_claim_string(claims, "sub"),
            workspace_id=_claim_string(claims, "workspace_id"),
            connector_id=_claim_string(claims, "connector_id"),
            request_id=_claim_string(claims, "request_id"),
            operation=_claim_string(claims, "operation", 64),
            session_id=_optional_string(claims, "session_id"),
            tool_call_id=_optional_string(claims, "tool_call_id"),
            binding_id=binding_id,
            binding_revision=binding_revision,
            workspace_member=claims.get("workspace_member") is True,
            expected_sso_uid=_optional_string(claims, "expected_sso_uid"),
        )

    def _validate_operation(
        self,
        actor: Actor,
        claims: dict[str, Any],
        method: str,
        path: str,
        body: bytes,
    ) -> None:
        if method == "POST" and path == "/mcp" and actor.operation in {"mcp_protocol", "mcp_tool"}:
            self._validate_mcp(actor, claims, body)
            return
        control_routes = {
            ("GET", "/v1/me"): "status",
            ("POST", "/v1/binding-attempts"): "binding_start",
            ("DELETE", "/v1/binding"): "binding_revoke",
            ("POST", "/v1/check-connection"): "connection_check",
        }
        expected_operation = control_routes.get((method, path))
        if method == "POST" and path in HISTORY_ROUTES:
            expected_operation = HISTORY_ROUTES[path]
        if method == "POST" and path in SKILL_ROUTES:
            expected_operation = SKILL_ROUTES[path]
        if method == "GET" and re.fullmatch(r"/v1/binding-attempts/[A-Za-z0-9_-]{1,128}", path):
            expected_operation = "binding_status"
        if expected_operation is None or actor.operation != expected_operation:
            raise SecurityError("OPERATION_FORBIDDEN", "The signed operation is not allowed for this request.", 403)

    def _validate_mcp(self, actor: Actor, claims: dict[str, Any], body: bytes) -> None:
        try:
            payload = json.loads(
                body.decode("utf-8"),
                object_pairs_hook=_unique_object,
                parse_constant=_reject_constant,
                parse_float=_finite_float,
            )
        except (UnicodeError, ValueError, RecursionError):
            raise SecurityError("INVALID_MCP_REQUEST", "The MCP request is invalid.", 400) from None
        if (
            not isinstance(payload, dict)
            or set(payload) - {"jsonrpc", "id", "method", "params"}
            or payload.get("jsonrpc") != "2.0"
            or not isinstance(payload.get("method"), str)
            or not isinstance(payload.get("params", {}), dict)
        ):
            raise SecurityError("INVALID_MCP_REQUEST", "The MCP request is invalid.", 400)
        rpc_method = payload["method"]
        if "id" in payload:
            request_identifier = payload["id"]
            if not (
                isinstance(request_identifier, str)
                and 0 < len(request_identifier) <= 256
                or type(request_identifier) is int
                and -(2**63) <= request_identifier <= 2**63 - 1
            ):
                raise SecurityError("INVALID_MCP_REQUEST", "The MCP request is invalid.", 400)
        elif rpc_method != "notifications/initialized":
            raise SecurityError("INVALID_MCP_REQUEST", "The MCP request is invalid.", 400)
        if actor.operation == "mcp_protocol":
            if rpc_method not in {"initialize", "notifications/initialized", "ping", "tools/list"}:
                raise SecurityError("OPERATION_FORBIDDEN", "The signed operation is not allowed for this request.", 403)
            if rpc_method == "notifications/initialized" and "id" in payload:
                raise SecurityError("INVALID_MCP_REQUEST", "The MCP request is invalid.", 400)
            return
        if rpc_method != "tools/call":
            raise SecurityError("OPERATION_FORBIDDEN", "The signed operation is not allowed for this request.", 403)
        if actor.session_id is None or actor.tool_call_id is None:
            raise SecurityError("OPERATION_FORBIDDEN", "The signed operation is not allowed for this request.", 403)
        tool_name = _claim_string(claims, "tool", 128)
        parameters = payload.get("params", {})
        if parameters.get("name") != tool_name or not isinstance(parameters.get("arguments"), dict):
            raise SecurityError("OPERATION_FORBIDDEN", "The signed operation is not allowed for this request.", 403)


def sign_request(
    private_key: str,
    kid: str,
    claims: dict[str, Any],
    method: str,
    path: str,
    body: bytes,
    ttl: int = 60,
) -> str:
    if not isinstance(kid, str) or not kid or len(kid) > 128:
        raise ValueError("A local signing key ID is required.")
    if type(ttl) is not int or not 1 <= ttl <= 60:
        raise ValueError("Token lifetime must be between 1 and 60 seconds.")
    if not isinstance(claims, dict) or not isinstance(body, bytes) or not _valid_request_target(method, path):
        raise ValueError("Valid claims and an exact HTTP request are required.")
    issued_at = int(time.time())
    signed_claims = dict(claims)
    signed_claims.update(
        method=method,
        path=path,
        body_sha256=hashlib.sha256(body).hexdigest(),
        iat=issued_at,
        exp=issued_at + ttl,
        jti=uuid.uuid4().hex,
    )
    return jwt.encode(signed_claims, private_key, algorithm="RS256", headers={"kid": kid})
