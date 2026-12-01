ARG ADAPTER_IMAGE=weknora-mcp-images/zloop-adapter:zloop-personal-0139
FROM ${ADAPTER_IMAGE}
COPY --chown=10001:10001 base/zloop_adapter /opt/zloop-adapter/zloop_adapter
COPY catalog.py business.py remote_tasks.py /opt/zloop-adapter/
COPY --chmod=0555 launch.py /opt/zloop-adapter/business-bin/zloop
CMD ["python", "/opt/zloop-adapter/business.py", "--config", "/etc/zloop/adapter.json"]
