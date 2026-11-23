from __future__ import annotations

import errno
import os
from pathlib import Path
import stat
from types import TracebackType


_LOCK_FAILURE = "The adapter state directory is already in use or cannot be locked."
_STATE_IN_USE = "The adapter state directory is already in use."
_INVALID_PATH = "The state lock must be an absolute regular file without links."


class StateLock:
    def __init__(self, path: Path) -> None:
        self._descriptor: int | None = None
        self._locked = False
        self.path = Path(path)
        if not self.path.is_absolute():
            raise ValueError(_INVALID_PATH)
        try:
            self._check_path()
            flags = os.O_RDWR | os.O_CREAT | getattr(os, "O_BINARY", 0) | getattr(os, "O_NOFOLLOW", 0)
            self._descriptor = os.open(self.path, flags, 0o600)
            opened = os.fstat(self._descriptor)
            self._check_path()
            current = self.path.lstat()
            if (
                not stat.S_ISREG(opened.st_mode)
                or (opened.st_dev, opened.st_ino) != (current.st_dev, current.st_ino)
            ):
                raise ValueError(_INVALID_PATH)
            os.lseek(self._descriptor, 0, os.SEEK_SET)
            try:
                if os.name == "nt":
                    import msvcrt

                    msvcrt.locking(self._descriptor, msvcrt.LK_NBLCK, 1)
                else:
                    import fcntl

                    fcntl.flock(self._descriptor, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except OSError as error:
                if error.errno in (errno.EACCES, errno.EAGAIN, errno.EDEADLK):
                    raise ValueError(_STATE_IN_USE) from None
                raise
            self._locked = True
            if opened.st_size == 0:
                os.lseek(self._descriptor, 0, os.SEEK_SET)
                os.write(self._descriptor, b"\0")
        except ValueError:
            self.close()
            raise
        except OSError:
            self.close()
            raise OSError(_LOCK_FAILURE) from None

    def _check_path(self) -> None:
        if self.path.is_symlink() or self.path.is_junction():
            raise ValueError(_INVALID_PATH)
        try:
            metadata = self.path.lstat()
        except FileNotFoundError:
            return
        if not stat.S_ISREG(metadata.st_mode):
            raise ValueError(_INVALID_PATH)

    def close(self) -> None:
        descriptor = self._descriptor
        if descriptor is None:
            return
        self._descriptor = None
        locked = self._locked
        self._locked = False
        try:
            if locked:
                if os.name == "nt":
                    import msvcrt

                    os.lseek(descriptor, 0, os.SEEK_SET)
                    msvcrt.locking(descriptor, msvcrt.LK_UNLCK, 1)
                else:
                    import fcntl

                    fcntl.flock(descriptor, fcntl.LOCK_UN)
        except OSError:
            raise OSError(_LOCK_FAILURE) from None
        finally:
            os.close(descriptor)

    def __enter__(self) -> StateLock:
        return self

    def __exit__(
        self,
        exception_type: type[BaseException] | None,
        exception: BaseException | None,
        traceback: TracebackType | None,
    ) -> None:
        self.close()

    def __del__(self) -> None:
        try:
            self.close()
        except Exception:
            pass
