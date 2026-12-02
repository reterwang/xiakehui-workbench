FROM python:3.12-slim-bookworm@sha256:44cf1793efa7c7a476bb0f2cff81443f4a072c90c1cb127e2924933daa3e8c64
ARG TARGETARCH
ARG FEISHU_CLI_ARCHIVE_URL
WORKDIR /opt/feishu-cli
COPY scripts/feishu-cli-release.json release.json
RUN python3 -c 'import hashlib,json,os,tarfile,urllib.request; from pathlib import Path; m=json.load(open("release.json")); a=os.environ.get("TARGETARCH") or {"x86_64":"amd64","aarch64":"arm64"}[os.uname().machine]; n="lark-cli-"+m["version"]+"-linux-"+a+".tar.gz"; url=os.environ.get("FEISHU_CLI_ARCHIVE_URL") or "https://github.com/"+m["repository"]+"/releases/download/v"+m["version"]+"/"+n; urllib.request.urlretrieve(url,"cli.tar.gz"); assert hashlib.sha256(Path("cli.tar.gz").read_bytes()).hexdigest()==m["archives"][a]; t=tarfile.open("cli.tar.gz"); t.extractall("/opt/feishu-cli/bin",filter="data"); Path("cli.tar.gz").unlink()' \
    && find /opt/feishu-cli/bin -name lark-cli -exec install -m755 '{}' /usr/local/bin/lark-cli \; \
    && lark-cli --version \
    && useradd -u 10001 -m cli \
    && mkdir -p /workspace /run/request && chown 10001:10001 /workspace /run/request
COPY deploy/feishu-cli/runner.py /opt/feishu-cli/runner.py
LABEL org.opencontainers.image.title="WeKnora Feishu CLI" \
      org.opencontainers.image.version="1.0.98" \
      org.opencontainers.image.licenses="MIT"
USER 10001:10001
WORKDIR /workspace
ENV HOME=/home/cli
ENTRYPOINT ["python3", "/opt/feishu-cli/runner.py"]
