#!/usr/local/bin/python3
import ctypes
import os
import platform
import sys
from pathlib import Path


class Ruleset(ctypes.Structure):
    _fields_ = [("handled_access_fs", ctypes.c_uint64)]


class PathRule(ctypes.Structure):
    _pack_ = 1
    _fields_ = [("allowed_access", ctypes.c_uint64), ("parent_fd", ctypes.c_int32)]


def isolate(worker, workspace, executable):
    if platform.machine() not in {"x86_64", "aarch64"}:
        raise OSError("Unsupported architecture for business tool isolation")
    libc = ctypes.CDLL(None, use_errno=True)
    create, add, restrict = 444, 445, 446
    abi = libc.syscall(create, None, 0, 1)
    if abi < 3:
        raise OSError("Business tools require Linux Landlock ABI 3 or newer")

    read_file = 1 << 2
    read_directory = read_file | (1 << 3)
    execute = 1
    handled = (1 << 15) - 1
    worker_access = handled & ~(execute | (1 << 6) | (1 << 9) | (1 << 10) | (1 << 11) | (1 << 12))

    rules = Ruleset(handled)
    rules_fd = libc.syscall(create, ctypes.byref(rules), ctypes.sizeof(rules), 0)
    if rules_fd < 0:
        raise OSError(ctypes.get_errno(), "Could not create business tool ruleset")

    def allow(path, access):
        if not path.exists():
            return
        descriptor = os.open(path, os.O_PATH | os.O_CLOEXEC)
        try:
            rule = PathRule(access, descriptor)
            if libc.syscall(add, rules_fd, 1, ctypes.byref(rule), 0) != 0:
                raise OSError(ctypes.get_errno(), "Could not add business tool access rule")
        finally:
            os.close(descriptor)

    try:
        allow(workspace, worker_access)
        for name in ("HOME", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME",
                     "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "ZLOOP_CONFIG_DIR"):
            directory = Path(os.environ[name])
            if not directory.is_relative_to(worker) or directory == worker:
                raise OSError("Invalid business tool runtime directory")
            allow(directory, worker_access)
        allow(executable, read_file | execute)
        for path in ("/bin", "/usr/bin", "/usr/local/bin", "/lib", "/lib64", "/usr/lib", "/usr/local/lib"):
            allow(Path(path), read_directory | execute)
        for path in ("/etc/hosts", "/etc/resolv.conf", "/etc/nsswitch.conf", "/etc/ld.so.cache", "/etc/localtime"):
            allow(Path(path), read_file)
        for path in ("/etc/ssl/certs", "/usr/share/zoneinfo", "/usr/share/git-core", "/usr/share/ca-certificates"):
            allow(Path(path), read_directory)
        for path in ("/dev/null", "/dev/urandom"):
            allow(Path(path), read_file | (1 << 1))
        if libc.prctl(38, 1, 0, 0, 0) != 0 or libc.syscall(restrict, rules_fd, 0) != 0:
            raise OSError(ctypes.get_errno(), "Could not restrict business tool filesystem access")
    finally:
        os.close(rules_fd)


if __name__ == "__main__":
    worker = Path.cwd()
    executable = Path(os.environ.pop("WEKNORA_ZLOOP_BIN"))
    workspace = Path(os.environ.pop("WEKNORA_ZLOOP_WORKSPACE"))
    if not workspace.is_relative_to(worker / "workspaces") or workspace.is_symlink():
        raise OSError("Invalid business tool workspace")
    stdin_path = os.environ.pop("WEKNORA_ZLOOP_STDIN", "")
    if stdin_path:
        with open(stdin_path, "rb") as source:
            os.dup2(source.fileno(), 0)
    os.chdir(workspace)
    isolate(worker, workspace, executable)
    os.execve(executable, [str(executable), *sys.argv[1:]], os.environ)
