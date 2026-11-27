ARG ADAPTER_IMAGE=weknora-mcp-images/zloop-adapter:zloop-personal-0139
FROM ${ADAPTER_IMAGE}
COPY catalog.py business.py remote_tasks.py /opt/zloop-adapter/
COPY --chmod=0555 launch.py /opt/zloop-adapter/business-bin/zloop
CMD ["python", "/opt/zloop-adapter/business.py", "--config", "/etc/zloop/adapter.json"]
