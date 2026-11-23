import argparse
from pathlib import Path

import uvicorn

from .config import load_config
from .demo import init_demo
from .server import create_app


USER_CONFIG = {
    "config": "config.local.json",
    "host": None,
    "port": None,
    "execution_mode": None,
    "demo_dir": ".demo",
}


def main() -> None:
    parser = argparse.ArgumentParser(description="Independent signed MCP to zloop CLI adapter")
    commands = parser.add_subparsers(dest="command", required=True)
    initialize = commands.add_parser("init-demo", help="Create dedicated local demo keys and mock-only config")
    initialize.add_argument("--dir", default=USER_CONFIG["demo_dir"])
    serve = commands.add_parser("serve", help="Run one adapter process")
    serve.add_argument("--config", default=USER_CONFIG["config"])
    serve.add_argument("--host", default=USER_CONFIG["host"])
    serve.add_argument("--port", type=int, default=USER_CONFIG["port"])
    serve.add_argument("--execution-mode", choices=["disabled", "mock", "live"], default=USER_CONFIG["execution_mode"])
    arguments = parser.parse_args()
    try:
        if arguments.command == "init-demo":
            path = init_demo(Path(arguments.dir))
            print(f"Created mock-only config: {path}")
            return
        config = load_config(Path(arguments.config), {
            "host": arguments.host, "port": arguments.port, "execution_mode": arguments.execution_mode,
        })
        uvicorn.run(create_app(config), host=config.host, port=config.port, access_log=False, workers=1)
    except (ValueError, OSError, TypeError) as error:
        parser.exit(2, f"Configuration error: {type(error).__name__}. Check the local configuration and file permissions.\n")


if __name__ == "__main__":
    main()
