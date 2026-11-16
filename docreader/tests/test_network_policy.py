import asyncio
import os
import unittest
from unittest.mock import patch

from docreader.utils.ssrf import is_ssrf_safe_url
from docreader.utils.ssrf_proxy import SSRFProxy


class TestUnrestrictedNetwork(unittest.IsolatedAsyncioTestCase):
    def test_url_policy_preserves_format_checks(self):
        with patch.dict(os.environ, {
            "WEKNORA_NETWORK_UNRESTRICTED": "true",
            "SSRF_DNS_WHITELIST_ONLY": "true",
        }):
            for url in (
                "http://192.168.95.47:3453/mcp", "http://localhost:9200",
                "http://service.internal:6379", "http://[::1]:8080",
            ):
                self.assertTrue(is_ssrf_safe_url(url)[0], url)
            for url in ("file:///etc/passwd", "http://", "http://host:99999"):
                self.assertFalse(is_ssrf_safe_url(url)[0], url)

    async def test_proxy_connects_to_internal_service(self):
        async def serve(reader, writer):
            try:
                await reader.readuntil(b"\r\n\r\n")
                writer.write(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
                await writer.drain()
            finally:
                writer.close()
                await writer.wait_closed()

        server = await asyncio.start_server(serve, "127.0.0.1", 0)
        port = server.sockets[0].getsockname()[1]
        try:
            with patch.dict(os.environ, {"WEKNORA_NETWORK_UNRESTRICTED": "true"}):
                async with SSRFProxy() as proxy:
                    reader, writer = await asyncio.open_connection("127.0.0.1", int(proxy.url.rsplit(":", 1)[1]))
                    writer.write(f"GET http://127.0.0.1:{port}/ HTTP/1.1\r\nHost: localhost\r\n\r\n".encode())
                    await writer.drain()
                    response = await reader.read()
                    self.assertIn(b"200 OK", response)
                    self.assertTrue(response.endswith(b"OK"))
                    writer.close()
                    await writer.wait_closed()
        finally:
            server.close()
            await server.wait_closed()
