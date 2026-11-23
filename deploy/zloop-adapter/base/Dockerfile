FROM docker.m.daocloud.io/library/python@sha256:935c3c5b12357a7e10caa9c1e6ca5692344d97cf229832ef584be2cec9fc03df
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1
WORKDIR /opt/zloop-adapter
COPY requirements.txt .
RUN pip install --no-cache-dir --disable-pip-version-check --timeout 20 --retries 2 --index-url https://pypi.tuna.tsinghua.edu.cn/simple -r requirements.txt
COPY --chown=10001:10001 zloop_adapter ./zloop_adapter
COPY --chmod=755 zloop /usr/local/bin/zloop
RUN install -d -m 0700 -o 10001 -g 10001 /var/lib/zloop
USER 10001:10001
EXPOSE 8766
CMD ["python", "-m", "zloop_adapter", "serve", "--config", "/etc/zloop/adapter.json"]
