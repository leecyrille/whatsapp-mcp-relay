"""Talks to the relay's agent port, and fetches pictures and sounds from the web without reaching the home network."""
from __future__ import annotations

import ipaddress
import socket
from pathlib import Path
from urllib.parse import quote, urlsplit

import httpx

MAX_IMAGE = 8 << 20
MAX_AUDIO = 2 << 20
DEFAULT_URL = "http://127.0.0.1:18707"


class RelayError(Exception):
    pass


def q(part: str) -> str:
    """One path segment, safely quoted."""
    return quote(str(part), safe="")


class Relay:
    def __init__(self, base: str, token: str, email: str, name: str, transport: httpx.BaseTransport | None = None):
        if not base.startswith(("http://127.0.0.1:", "http://localhost:")):
            raise RelayError("the relay must be on localhost")
        self.base = base.rstrip("/")
        self.email = email
        self.name = name
        self._headers = {"X-Dash-Token": token, "X-Verified-Email": email, "X-Agent-Name": name}
        self._transport = transport

    @classmethod
    def from_config(cls, cfg: dict, email: str, name: str) -> "Relay":
        token_file = cfg.get("agent_token_file")
        if not token_file:
            raise RelayError("dashboards.json has no agent_token_file")
        try:
            token = Path(token_file).read_text(encoding="utf-8").strip()
        except OSError:
            raise RelayError("the relay's dashboard token isn't there yet; is wa-relay running with dashboards on?")
        return cls(cfg.get("relay_url") or DEFAULT_URL, token, email, name)

    def _client(self, timeout: float) -> httpx.Client:
        return httpx.Client(timeout=timeout, transport=self._transport, follow_redirects=False)

    def _do(self, method: str, path: str, *, json_body=None, params=None, content=None, headers=None, timeout=20.0):
        params = {k: v for k, v in (params or {}).items() if v not in (None, "")}
        try:
            with self._client(timeout) as c:
                r = c.request(method, self.base + path, json=json_body, params=params, content=content,
                              headers={**self._headers, **(headers or {})})
        except httpx.HTTPError as exc:
            raise RelayError(f"the dashboards service on the home PC isn't answering ({type(exc).__name__})")
        if r.headers.get("content-type", "").startswith("application/json"):
            data = r.json()
            if r.status_code >= 400:
                raise RelayError(data.get("error") or f"error {r.status_code}")
            return data
        if r.status_code >= 400:
            raise RelayError(f"error {r.status_code}")
        return r

    def get(self, path: str, _timeout: float = 20.0, **params):
        return self._do("GET", path, params=params, timeout=_timeout)

    def post(self, path: str, body: dict, **params):
        return self._do("POST", path, json_body=body, params=params)

    def patch(self, path: str, body: dict, **params):
        return self._do("PATCH", path, json_body=body, params=params)

    def delete(self, path: str, **params):
        return self._do("DELETE", path, params=params)

    def upload(self, data: bytes, name: str, content_type: str) -> dict:
        r = self._do("POST", "/agent/media", content=data, params={"name": name},
                     headers={"Content-Type": content_type or "application/octet-stream"}, timeout=60.0)
        return r["media"]

    def media(self, media_id: str) -> tuple[bytes, str]:
        r = self._do("GET", f"/agent/media/{q(media_id)}")
        if isinstance(r, dict):
            raise RelayError("not a file")
        return r.content, r.headers.get("content-type", "application/octet-stream")


def _public(host: str) -> bool:
    """True only if every address the name resolves to is on the public internet."""
    try:
        infos = socket.getaddrinfo(host, 443, proto=socket.IPPROTO_TCP)
    except socket.gaierror:
        return False
    if not infos:
        return False
    for info in infos:
        ip = ipaddress.ip_address(info[4][0].split("%")[0])
        if not ip.is_global or ip.is_multicast:
            return False
    return True


def fetch_public(url: str, limit: int, resolver=_public, transport: httpx.BaseTransport | None = None) -> tuple[bytes, str]:
    """Download a picture or sound from a public https address. Redirects are followed only to other public
    https addresses, so an agent can't use this to read anything on the home network."""
    for _ in range(4):
        parts = urlsplit(url)
        if parts.scheme != "https" or not parts.hostname:
            raise RelayError("pictures and sounds can only come from public https links")
        if not resolver(parts.hostname):
            raise RelayError("that link isn't on the public internet")
        try:
            with httpx.Client(timeout=20.0, follow_redirects=False, transport=transport) as c:
                with c.stream("GET", url, headers={"User-Agent": "dashboards-mcp/1"}) as r:
                    if r.status_code in (301, 302, 303, 307, 308) and r.headers.get("location"):
                        url = str(httpx.URL(url).join(r.headers["location"]))
                        continue
                    if r.status_code != 200:
                        raise RelayError(f"couldn't download it (HTTP {r.status_code})")
                    data = bytearray()
                    for chunk in r.iter_bytes():
                        data.extend(chunk)
                        if len(data) > limit:
                            raise RelayError(f"that file is too big (at most {limit >> 20} MB)")
                    return bytes(data), r.headers.get("content-type", "")
        except httpx.HTTPError as exc:
            raise RelayError(f"couldn't download it ({type(exc).__name__})")
    raise RelayError("too many redirects")
