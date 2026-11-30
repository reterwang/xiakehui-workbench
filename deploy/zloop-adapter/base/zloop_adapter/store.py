from __future__ import annotations

import math
import secrets
import sqlite3
import time
import uuid
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Iterator


class Store:
    def __init__(self, path: Path):
        self.path = Path(path)
        self.path.parent.mkdir(parents=True, exist_ok=True)
        with self._connection() as connection:
            connection.execute("PRAGMA journal_mode = WAL")
        statements = (
            """CREATE TABLE IF NOT EXISTS bindings (
                sub TEXT PRIMARY KEY,
                binding_id TEXT NOT NULL UNIQUE,
                status TEXT NOT NULL CHECK (
                    status IN ('pending', 'connected', 'reauth_required', 'revoked')
                ),
                generation INTEGER NOT NULL,
                revision INTEGER NOT NULL,
                worker_ref TEXT,
                uid TEXT,
                masked_account TEXT,
                verified_at REAL
            )""",
            """CREATE TABLE IF NOT EXISTS attempts (
                attempt_id TEXT PRIMARY KEY,
                sub TEXT NOT NULL REFERENCES bindings(sub),
                workspace_id TEXT NOT NULL,
                generation INTEGER NOT NULL,
                worker_ref TEXT NOT NULL UNIQUE,
                expected_uid TEXT NOT NULL,
                status TEXT NOT NULL CHECK (
                    status IN ('pending', 'connected', 'failed', 'cancelled', 'expired')
                ),
                created_at REAL NOT NULL,
                expires_at REAL NOT NULL,
                error_code TEXT,
                consumed_at REAL
            )""",
            "CREATE INDEX IF NOT EXISTS attempts_by_owner ON attempts(sub, status)",
            """CREATE TABLE IF NOT EXISTS nonces (
                issuer TEXT NOT NULL,
                jti TEXT NOT NULL,
                expires_at REAL NOT NULL,
                PRIMARY KEY (issuer, jti)
            )""",
            "CREATE INDEX IF NOT EXISTS nonces_by_expiry ON nonces(expires_at)",
            """CREATE TABLE IF NOT EXISTS handles (
                handle TEXT PRIMARY KEY,
                sub TEXT NOT NULL REFERENCES bindings(sub),
                workspace_id TEXT NOT NULL,
                binding_id TEXT NOT NULL,
                revision INTEGER NOT NULL,
                upstream_id TEXT NOT NULL,
                expires_at REAL NOT NULL,
                history_metadata TEXT,
                skill_metadata TEXT
            )""",
            "CREATE INDEX IF NOT EXISTS handles_by_owner ON handles(sub)",
            """CREATE TABLE IF NOT EXISTS audit_events (
                event_id INTEGER PRIMARY KEY AUTOINCREMENT,
                created_at REAL NOT NULL,
                request_id TEXT NOT NULL,
                sub TEXT NOT NULL,
                workspace_id TEXT NOT NULL,
                tool TEXT NOT NULL,
                outcome TEXT NOT NULL,
                duration_ms REAL NOT NULL
            )""",
        )
        with self._transaction() as connection:
            for statement in statements:
                connection.execute(statement)
            columns = {row["name"] for row in connection.execute("PRAGMA table_info(handles)")}
            if "history_metadata" not in columns:
                connection.execute("ALTER TABLE handles ADD COLUMN history_metadata TEXT")
            if "skill_metadata" not in columns:
                connection.execute("ALTER TABLE handles ADD COLUMN skill_metadata TEXT")

    @contextmanager
    def _connection(self) -> Iterator[sqlite3.Connection]:
        connection = sqlite3.connect(self.path, timeout=5, isolation_level=None)
        connection.row_factory = sqlite3.Row
        connection.execute("PRAGMA busy_timeout = 5000")
        connection.execute("PRAGMA foreign_keys = ON")
        try:
            yield connection
        finally:
            connection.close()

    @contextmanager
    def _transaction(self) -> Iterator[sqlite3.Connection]:
        with self._connection() as connection:
            connection.execute("BEGIN IMMEDIATE")
            try:
                yield connection
                connection.commit()
            except BaseException:
                connection.rollback()
                raise

    @staticmethod
    def _as_dict(row: sqlite3.Row | None) -> dict[str, Any] | None:
        return dict(row) if row is not None else None

    @staticmethod
    def _expiry(now: float, ttl_seconds: float) -> float:
        duration = float(ttl_seconds)
        expires_at = now + duration
        if not math.isfinite(duration) or duration <= 0 or not math.isfinite(expires_at):
            raise ValueError("TTL must be a finite positive number")
        return expires_at

    def _invalidate_pending(
        self, connection: sqlite3.Connection, sub: str, generation: int
    ) -> bool:
        updated = connection.execute(
            """UPDATE bindings
               SET status = 'reauth_required', generation = generation + 1,
                   revision = revision + 1, worker_ref = NULL, uid = NULL,
                   masked_account = NULL, verified_at = NULL
               WHERE sub = ? AND generation = ? AND status = 'pending'""",
            (sub, generation),
        ).rowcount
        if updated:
            connection.execute("DELETE FROM handles WHERE sub = ?", (sub,))
        return bool(updated)

    def _expire_pending(
        self, connection: sqlite3.Connection, sub: str, now: float
    ) -> None:
        attempts = connection.execute(
            """SELECT generation FROM attempts
               WHERE sub = ? AND status = 'pending' AND expires_at <= ?""",
            (sub, now),
        ).fetchall()
        connection.execute(
            """UPDATE attempts SET status = 'expired',
                   error_code = 'BINDING_ATTEMPT_EXPIRED', consumed_at = ?
               WHERE sub = ? AND status = 'pending' AND expires_at <= ?""",
            (now, sub, now),
        )
        for attempt in attempts:
            self._invalidate_pending(connection, sub, attempt["generation"])

    def get_binding(self, sub: str) -> dict[str, Any] | None:
        with self._transaction() as connection:
            self._expire_pending(connection, sub, time.time())
            return self._as_dict(
                connection.execute("SELECT * FROM bindings WHERE sub = ?", (sub,)).fetchone()
            )

    def begin_attempt(
        self,
        sub: str,
        workspace_id: str,
        expected_uid: str,
        ttl_seconds: float = 180,
    ) -> tuple[dict[str, Any], dict[str, Any]]:
        if not isinstance(expected_uid, str) or not expected_uid:
            raise ValueError("Expected UID must be a nonempty string")
        now = time.time()
        expires_at = self._expiry(now, ttl_seconds)
        attempt_id = uuid.uuid4().hex
        worker_ref = uuid.uuid4().hex
        with self._transaction() as connection:
            existing = connection.execute(
                "SELECT binding_id, generation, revision FROM bindings WHERE sub = ?",
                (sub,),
            ).fetchone()
            binding_id = existing["binding_id"] if existing else uuid.uuid4().hex
            generation = existing["generation"] + 1 if existing else 1
            revision = existing["revision"] + 1 if existing else 1
            connection.execute(
                """INSERT INTO bindings
                   (sub, binding_id, status, generation, revision)
                   VALUES (?, ?, 'pending', ?, ?)
                   ON CONFLICT(sub) DO UPDATE SET status = 'pending',
                       generation = excluded.generation, revision = excluded.revision,
                       worker_ref = NULL, uid = NULL, masked_account = NULL,
                       verified_at = NULL""",
                (sub, binding_id, generation, revision),
            )
            connection.execute(
                """UPDATE attempts SET status = 'cancelled',
                       error_code = 'BINDING_ATTEMPT_SUPERSEDED', consumed_at = ?
                   WHERE sub = ? AND status = 'pending'""",
                (now, sub),
            )
            connection.execute("DELETE FROM handles WHERE sub = ?", (sub,))
            connection.execute(
                """INSERT INTO attempts
                   (attempt_id, sub, workspace_id, generation, worker_ref, expected_uid,
                    status, created_at, expires_at)
                   VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?)""",
                (
                    attempt_id,
                    sub,
                    workspace_id,
                    generation,
                    worker_ref,
                    expected_uid,
                    now,
                    expires_at,
                ),
            )
            binding = dict(
                connection.execute("SELECT * FROM bindings WHERE sub = ?", (sub,)).fetchone()
            )
            attempt = dict(
                connection.execute(
                    "SELECT * FROM attempts WHERE attempt_id = ?", (attempt_id,)
                ).fetchone()
            )
            return binding, attempt

    def finish_attempt(self, attempt_id: str, uid: str, masked_account: str) -> bool:
        with self._transaction() as connection:
            now = time.time()
            attempt = connection.execute(
                "SELECT * FROM attempts WHERE attempt_id = ?", (attempt_id,)
            ).fetchone()
            if attempt is None or attempt["status"] != "pending":
                return False
            self._expire_pending(connection, attempt["sub"], now)
            if attempt["expires_at"] <= now:
                return False
            error_code = None
            if uid != attempt["expected_uid"]:
                error_code = "IDENTITY_MISMATCH"
            elif connection.execute(
                "SELECT 1 FROM bindings WHERE status = 'connected' AND uid = ? AND sub <> ?",
                (uid, attempt["sub"]),
            ).fetchone():
                error_code = "IDENTITY_ALREADY_BOUND"
            if error_code:
                connection.execute(
                    """UPDATE attempts SET status = 'failed',
                           error_code = ?, consumed_at = ?
                       WHERE attempt_id = ? AND status = 'pending'""",
                    (error_code, now, attempt_id),
                )
                self._invalidate_pending(connection, attempt["sub"], attempt["generation"])
                return False
            updated = connection.execute(
                """UPDATE bindings SET status = 'connected', worker_ref = ?, uid = ?,
                       masked_account = ?, verified_at = ?
                   WHERE sub = ? AND generation = ? AND status = 'pending'""",
                (
                    attempt["worker_ref"],
                    uid,
                    masked_account,
                    now,
                    attempt["sub"],
                    attempt["generation"],
                ),
            ).rowcount
            if not updated:
                return False
            connection.execute(
                """UPDATE attempts SET status = 'connected', consumed_at = ?
                   WHERE attempt_id = ? AND status = 'pending'""",
                (now, attempt_id),
            )
            return True

    def fail_attempt(self, attempt_id: str, code: str) -> bool:
        with self._transaction() as connection:
            attempt = connection.execute(
                "SELECT sub, generation, status FROM attempts WHERE attempt_id = ?",
                (attempt_id,),
            ).fetchone()
            if attempt is None or attempt["status"] != "pending":
                return False
            connection.execute(
                """UPDATE attempts SET status = 'failed', error_code = ?, consumed_at = ?
                   WHERE attempt_id = ? AND status = 'pending'""",
                (code, time.time(), attempt_id),
            )
            self._invalidate_pending(connection, attempt["sub"], attempt["generation"])
            return True

    def get_attempt(self, sub: str, attempt_id: str) -> dict[str, Any] | None:
        with self._transaction() as connection:
            self._expire_pending(connection, sub, time.time())
            return self._as_dict(
                connection.execute(
                    "SELECT * FROM attempts WHERE attempt_id = ? AND sub = ?",
                    (attempt_id, sub),
                ).fetchone()
            )

    def get_pending_attempt(self, sub: str) -> dict[str, Any] | None:
        with self._transaction() as connection:
            self._expire_pending(connection, sub, time.time())
            return self._as_dict(
                connection.execute(
                    """SELECT attempts.* FROM attempts JOIN bindings USING(sub)
                       WHERE attempts.sub = ? AND attempts.status = 'pending'
                           AND bindings.status = 'pending'
                           AND attempts.generation = bindings.generation""",
                    (sub,),
                ).fetchone()
            )

    def revoke(self, sub: str) -> dict[str, Any] | None:
        with self._transaction() as connection:
            updated = connection.execute(
                """UPDATE bindings SET status = 'revoked', generation = generation + 1,
                       revision = revision + 1, worker_ref = NULL, uid = NULL,
                       masked_account = NULL, verified_at = NULL
                   WHERE sub = ?""",
                (sub,),
            ).rowcount
            if not updated:
                return None
            connection.execute(
                """UPDATE attempts SET status = 'cancelled',
                       error_code = 'BINDING_REVOKED', consumed_at = ?
                   WHERE sub = ? AND status = 'pending'""",
                (time.time(), sub),
            )
            connection.execute("DELETE FROM handles WHERE sub = ?", (sub,))
            return dict(
                connection.execute("SELECT * FROM bindings WHERE sub = ?", (sub,)).fetchone()
            )

    def mark_reauth(self, sub: str, binding_id: str, revision: int) -> bool:
        with self._transaction() as connection:
            updated = connection.execute(
                """UPDATE bindings SET status = 'reauth_required', revision = revision + 1,
                       verified_at = NULL
                   WHERE sub = ? AND binding_id = ? AND revision = ?
                       AND status = 'connected'""",
                (sub, binding_id, revision),
            ).rowcount
            if updated:
                connection.execute("DELETE FROM handles WHERE sub = ?", (sub,))
            return bool(updated)

    def touch_verified(self, sub: str, binding_id: str, revision: int) -> bool:
        with self._transaction() as connection:
            return bool(
                connection.execute(
                    """UPDATE bindings SET verified_at = ?
                       WHERE sub = ? AND binding_id = ? AND revision = ?
                           AND status = 'connected'""",
                    (time.time(), sub, binding_id, revision),
                ).rowcount
            )

    def _binding_is_current(
        self, connection: sqlite3.Connection, sub: str, binding_id: str, revision: int
    ) -> bool:
        return (
            connection.execute(
                """SELECT 1 FROM bindings WHERE sub = ? AND binding_id = ?
                       AND revision = ? AND status = 'connected'""",
                (sub, binding_id, revision),
            ).fetchone()
            is not None
        )

    def binding_is_current(self, sub: str, binding_id: str, revision: int) -> bool:
        with self._connection() as connection:
            return self._binding_is_current(connection, sub, binding_id, revision)

    def consume_nonce(self, issuer: str, jti: str, expires_at: float) -> bool:
        if not issuer or not jti or not math.isfinite(expires_at):
            return False
        with self._transaction() as connection:
            now = time.time()
            if expires_at <= now:
                return False
            connection.execute("DELETE FROM nonces WHERE expires_at <= ?", (now,))
            return bool(
                connection.execute(
                    "INSERT OR IGNORE INTO nonces(issuer, jti, expires_at) VALUES (?, ?, ?)",
                    (issuer, jti, expires_at),
                ).rowcount
            )

    def save_handle(
        self,
        sub: str,
        workspace_id: str,
        binding_id: str,
        revision: int,
        upstream_id: str,
        ttl_seconds: float = 600,
        history_metadata: str | None = None,
        skill_metadata: str | None = None,
    ) -> str:
        if not upstream_id:
            raise ValueError("Upstream ID is required")
        handle = secrets.token_urlsafe(32)
        with self._transaction() as connection:
            now = time.time()
            expires_at = self._expiry(now, ttl_seconds)
            if not self._binding_is_current(connection, sub, binding_id, revision):
                raise ValueError("Binding is not current")
            connection.execute("DELETE FROM handles WHERE expires_at <= ?", (now,))
            connection.execute(
                """INSERT INTO handles
                   (handle, sub, workspace_id, binding_id, revision, upstream_id, expires_at,
                    history_metadata, skill_metadata)
                   VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)""",
                (handle, sub, workspace_id, binding_id, revision, upstream_id, expires_at,
                 history_metadata, skill_metadata),
            )
        return handle

    def resolve_handle(
        self,
        sub: str,
        workspace_id: str,
        binding_id: str,
        revision: int,
        handle: str,
    ) -> str | None:
        row = self._resolve_handle(sub, workspace_id, binding_id, revision, handle)
        return row["upstream_id"] if row and row["history_metadata"] is None and row["skill_metadata"] is None else None

    def resolve_history_handle(self, sub, workspace_id, binding_id, revision, handle):
        row = self._resolve_handle(sub, workspace_id, binding_id, revision, handle)
        if row and row["history_metadata"] is not None:
            return row["upstream_id"], row["history_metadata"]
        return None

    def resolve_skill_handle(self, sub, workspace_id, binding_id, revision, handle):
        row = self._resolve_handle(sub, workspace_id, binding_id, revision, handle)
        if row and row["skill_metadata"] is not None:
            return row["upstream_id"], row["skill_metadata"]
        return None

    def _resolve_handle(self, sub, workspace_id, binding_id, revision, handle):
        with self._connection() as connection:
            return connection.execute(
                """SELECT handles.upstream_id, handles.history_metadata, handles.skill_metadata
                   FROM handles JOIN bindings USING(sub)
                   WHERE handles.handle = ? AND handles.sub = ?
                       AND handles.workspace_id = ? AND handles.binding_id = ?
                       AND handles.revision = ? AND handles.expires_at > ?
                       AND bindings.binding_id = handles.binding_id
                       AND bindings.revision = handles.revision
                       AND bindings.status = 'connected'""",
                (handle, sub, workspace_id, binding_id, revision, time.time()),
            ).fetchone()

    def audit(
        self,
        request_id: str,
        sub: str,
        workspace_id: str,
        tool: str,
        outcome: str,
        duration_ms: float,
    ) -> None:
        with self._transaction() as connection:
            connection.execute(
                """INSERT INTO audit_events
                   (created_at, request_id, sub, workspace_id, tool, outcome, duration_ms)
                   VALUES (?, ?, ?, ?, ?, ?, ?)""",
                (time.time(), request_id, sub, workspace_id, tool, outcome, duration_ms),
            )

    def recover_pending(self) -> int:
        with self._transaction() as connection:
            attempts = connection.execute(
                "SELECT sub, generation FROM attempts WHERE status = 'pending'"
            ).fetchall()
            connection.execute(
                """UPDATE attempts SET status = 'cancelled',
                       error_code = 'ADAPTER_RESTARTED', consumed_at = ?
                   WHERE status = 'pending'""",
                (time.time(),),
            )
            for attempt in attempts:
                self._invalidate_pending(connection, attempt["sub"], attempt["generation"])
            return len(attempts)

    def retained_workers(self) -> set[str]:
        with self._connection() as connection:
            rows = connection.execute(
                """SELECT worker_ref FROM bindings
                   WHERE status = 'connected' AND worker_ref IS NOT NULL
                   UNION
                   SELECT attempts.worker_ref FROM attempts JOIN bindings USING(sub)
                   WHERE attempts.status = 'pending' AND bindings.status = 'pending'
                       AND attempts.generation = bindings.generation
                       AND attempts.expires_at > ?""",
                (time.time(),),
            ).fetchall()
            return {row["worker_ref"] for row in rows}
