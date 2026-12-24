#!/usr/bin/env python3
"""Experimental iOS Gateway prototype for a-Shell mini.

This is a lab prototype, not a supported product. iOS support is not claimed.
The script uses only the Python standard library.
"""

from __future__ import annotations

import argparse
import ipaddress
import json
import signal
import socket
import ssl
import struct
import sys
import threading
import time
from pathlib import Path

MAX_HELLO = 16 << 10
DNS_TTL = 30
DNS_MAX_INFLIGHT = 128
SNI_MAX_CONNS = 128
DNS_UDP_TIMEOUT = 3.0
DNS_TCP_TIMEOUT = 5.0
HELLO_WAIT = 8.0
SOCKS_TIMEOUT = 12.0
RELAY_IDLE = 300.0
STOP_WAIT = 5.0
HTTPS_PROBE_HOST = "www.google.com"
HTTPS_PROBE_PATH = "/generate_204"

# Fallback copy of profiles/youtube.json for a single-file run in a-Shell.
BUILTIN_YOUTUBE_DOMAINS = (
    "youtube.com",
    "youtu.be",
    "youtube-nocookie.com",
    "youtubekids.com",
    "googlevideo.com",
    "ytimg.com",
    "ggpht.com",
    "youtubei.googleapis.com",
)

TYPE_A = 1
TYPE_CNAME = 5
TYPE_AAAA = 28
TYPE_SVCB = 64
TYPE_HTTPS = 65
CLASS_IN = 1
RCODE_NOERROR = 0
RCODE_SERVFAIL = 2
RCODE_REFUSED = 5
RCODE_NOTIMP = 4


def log(message: str) -> None:
    stamp = time.strftime("%H:%M:%S")
    print(f"[ios-gateway {stamp}] {message}", flush=True)


def normalize_name(name: str) -> str:
    return name.strip().rstrip(".").lower()


def parse_ipv4(value: str) -> ipaddress.IPv4Address | None:
    try:
        return ipaddress.IPv4Address(value.strip())
    except (ipaddress.AddressValueError, ValueError):
        return None


def is_lan_or_loopback(ip: ipaddress.IPv4Address) -> bool:
    return bool(ip.is_private or ip.is_loopback)


class Matcher:
    def __init__(self, domains: list[str] | tuple[str, ...]) -> None:
        self._exact: set[str] = set()
        self._suffix: list[str] = []
        for domain in domains:
            name = normalize_name(domain)
            if not name:
                continue
            self._exact.add(name)
            self._suffix.append(name)

    def allowed(self, name: str) -> bool:
        normalized = normalize_name(name)
        if not normalized or parse_ipv4(normalized) is not None:
            return False
        if normalized in self._exact:
            return True
        return any(normalized.endswith("." + suffix) for suffix in self._suffix)

    def domains(self) -> list[str]:
        return list(self._suffix)


def load_youtube_profile(path: str | None = None) -> tuple[str, list[str], str]:
    candidates: list[Path] = []
    if path:
        candidates.append(Path(path))
    here = Path(__file__).resolve().parent
    candidates.extend(
        [
            here / "youtube.json",
            here.parent.parent / "profiles" / "youtube.json",
            Path("profiles/youtube.json"),
            Path("youtube.json"),
        ]
    )
    seen: set[Path] = set()
    for candidate in candidates:
        resolved = candidate if candidate.is_absolute() else Path.cwd() / candidate
        try:
            resolved = resolved.resolve()
        except OSError:
            continue
        if resolved in seen or not resolved.is_file():
            continue
        seen.add(resolved)
        data = json.loads(resolved.read_text(encoding="utf-8"))
        domains = [normalize_name(item) for item in data.get("domains", []) if normalize_name(item)]
        if not domains:
            raise ValueError(f"profile has no domains: {resolved}")
        return str(data.get("name") or "youtube"), domains, str(resolved)
    if path:
        raise FileNotFoundError(f"profile not found: {path}")
    return "youtube", list(BUILTIN_YOUTUBE_DOMAINS), "builtin"


def decode_dns_name(buf: bytes, offset: int) -> tuple[str, int]:
    labels: list[str] = []
    jumped = False
    end = offset
    seen = 0
    while True:
        if offset >= len(buf):
            raise ValueError("truncated dns name")
        length = buf[offset]
        if length == 0:
            if not jumped:
                end = offset + 1
            break
        if length & 0xC0 == 0xC0:
            if offset + 1 >= len(buf):
                raise ValueError("truncated dns pointer")
            pointer = ((length & 0x3F) << 8) | buf[offset + 1]
            if not jumped:
                end = offset + 2
            offset = pointer
            jumped = True
            seen += 1
            if seen > 16:
                raise ValueError("dns pointer loop")
            continue
        if length & 0xC0:
            raise ValueError("invalid dns label")
        offset += 1
        if offset + length > len(buf):
            raise ValueError("truncated dns label")
        labels.append(buf[offset : offset + length].decode("ascii", "strict"))
        offset += length
        if not jumped:
            end = offset
        if len(labels) > 127:
            raise ValueError("dns name too long")
    return ".".join(labels), end


def encode_dns_name(name: str) -> bytes:
    out = bytearray()
    normalized = normalize_name(name)
    if normalized:
        for label in normalized.split("."):
            raw = label.encode("ascii")
            if not raw or len(raw) > 63:
                raise ValueError("invalid dns label")
            out.append(len(raw))
            out.extend(raw)
    out.append(0)
    return bytes(out)


def parse_dns_question(packet: bytes) -> tuple[int, int, str, int, int]:
    if len(packet) < 12:
        raise ValueError("short dns packet")
    msg_id, flags, qdcount, _, _, _ = struct.unpack("!HHHHHH", packet[:12])
    if qdcount < 1:
        raise ValueError("dns question missing")
    name, offset = decode_dns_name(packet, 12)
    if offset + 4 > len(packet):
        raise ValueError("truncated dns question")
    qtype, qclass = struct.unpack("!HH", packet[offset : offset + 4])
    return msg_id, flags, name, qtype, qclass


def build_dns_reply(
    request: bytes,
    rcode: int,
    answers: list[tuple[int, bytes]] | None = None,
    authoritative: bool = False,
) -> bytes:
    msg_id, flags, _, _, _ = parse_dns_question(request)
    _, qend = decode_dns_name(request, 12)
    question = request[12 : qend + 4]
    rd = flags & 0x0100
    ra = 0x0080
    aa = 0x0400 if authoritative else 0
    qr = 0x8000
    opcode = flags & 0x7800
    resp_flags = qr | opcode | aa | rd | ra | (rcode & 0x0F)
    answers = answers or []
    header = struct.pack("!HHHHHH", msg_id, resp_flags, 1, len(answers), 0, 0)
    body = bytearray(question)
    for rtype, rdata in answers:
        body.extend(b"\xc0\x0c")
        body.extend(struct.pack("!HHIH", rtype, CLASS_IN, DNS_TTL, len(rdata)))
        body.extend(rdata)
    return header + bytes(body)


def dns_rcode_only(request: bytes, rcode: int) -> bytes:
    try:
        return build_dns_reply(request, rcode)
    except ValueError:
        if len(request) < 2:
            return b""
        msg_id = struct.unpack("!H", request[:2])[0]
        flags = 0x8000 | (rcode & 0x0F)
        return struct.pack("!HHHHHH", msg_id, flags, 0, 0, 0, 0)


def parse_sni(buf: bytes) -> tuple[str, bool, str | None]:
    if len(buf) < 5:
        return "", False, None
    if buf[0] != 0x16:
        return "", True, "not a tls handshake record"
    rec_len = struct.unpack("!H", buf[3:5])[0]
    if rec_len <= 0 or rec_len > MAX_HELLO:
        return "", True, "invalid tls record length"
    if len(buf) < 5 + rec_len:
        return "", False, None
    handshake = buf[5 : 5 + rec_len]
    if len(handshake) < 4:
        return "", True, "short handshake"
    if handshake[0] != 0x01:
        return "", True, "not a client hello"
    hs_len = (handshake[1] << 16) | (handshake[2] << 8) | handshake[3]
    if hs_len < 34 or hs_len > MAX_HELLO:
        return "", True, "invalid client hello length"
    if len(handshake) < 4 + hs_len:
        return "", False, None
    try:
        sni = sni_from_hello(handshake[4 : 4 + hs_len])
    except ValueError as exc:
        return "", True, str(exc)
    return sni, True, None


def sni_from_hello(body: bytes) -> str:
    if len(body) < 34:
        raise ValueError("short client hello body")
    pos = 34
    if pos >= len(body):
        raise ValueError("missing session id")
    sid_len = body[pos]
    pos += 1 + sid_len
    if pos + 2 > len(body):
        raise ValueError("missing cipher suites")
    cs_len = struct.unpack("!H", body[pos : pos + 2])[0]
    pos += 2 + cs_len
    if pos >= len(body):
        raise ValueError("missing compression")
    comp_len = body[pos]
    pos += 1 + comp_len
    if pos == len(body):
        raise ValueError("sni missing")
    if pos + 2 > len(body):
        raise ValueError("missing extensions")
    ext_len = struct.unpack("!H", body[pos : pos + 2])[0]
    pos += 2
    end = pos + ext_len
    if end > len(body):
        raise ValueError("truncated extensions")
    while pos + 4 <= end:
        typ = struct.unpack("!H", body[pos : pos + 2])[0]
        length = struct.unpack("!H", body[pos + 2 : pos + 4])[0]
        pos += 4
        if pos + length > end:
            raise ValueError("truncated extension")
        if typ == 0:
            return parse_sni_ext(body[pos : pos + length])
        pos += length
    raise ValueError("sni missing")


def parse_sni_ext(ext: bytes) -> str:
    if len(ext) < 5:
        raise ValueError("short sni extension")
    list_len = struct.unpack("!H", ext[0:2])[0]
    if list_len + 2 > len(ext):
        raise ValueError("truncated sni list")
    pos = 2
    end = 2 + list_len
    while pos + 3 <= end:
        name_type = ext[pos]
        name_len = struct.unpack("!H", ext[pos + 1 : pos + 3])[0]
        pos += 3
        if pos + name_len > end:
            raise ValueError("truncated sni name")
        if name_type == 0:
            name = ext[pos : pos + name_len].decode("ascii", "strict")
            if not name:
                raise ValueError("empty sni")
            return name
        pos += name_len
    raise ValueError("sni missing")


def read_client_hello(sock: socket.socket) -> tuple[bytes, str]:
    buf = bytearray()
    while len(buf) < MAX_HELLO:
        chunk = sock.recv(1024)
        if not chunk:
            if not buf:
                raise ValueError("empty client hello")
            raise ValueError("incomplete client hello")
        buf.extend(chunk)
        sni, done, err = parse_sni(bytes(buf))
        if err:
            raise ValueError(err)
        if done:
            return bytes(buf), sni
    raise ValueError("client hello too large")


def recv_exact(sock: socket.socket, size: int) -> bytes:
    buf = bytearray()
    while len(buf) < size:
        chunk = sock.recv(size - len(buf))
        if not chunk:
            raise OSError("connection closed")
        buf.extend(chunk)
    return bytes(buf)


def socks5_connect(proxy_host: str, proxy_port: int, dest_host: str, dest_port: int, timeout: float) -> socket.socket:
    if not dest_host or dest_port <= 0 or dest_port > 65535:
        raise ValueError("invalid destination")
    host_bytes = dest_host.encode("idna")
    if len(host_bytes) > 255:
        raise ValueError("destination host too long")
    conn = socket.create_connection((proxy_host, proxy_port), timeout=timeout)
    try:
        conn.settimeout(timeout)
        conn.sendall(b"\x05\x01\x00")
        method = recv_exact(conn, 2)
        if method[0] != 0x05 or method[1] != 0x00:
            raise OSError("socks no-auth method rejected")
        request = b"\x05\x01\x00\x03" + bytes([len(host_bytes)]) + host_bytes + struct.pack("!H", dest_port)
        conn.sendall(request)
        header = recv_exact(conn, 4)
        if header[0] != 0x05 or header[1] != 0x00:
            raise OSError("socks connect failed")
        atyp = header[3]
        if atyp == 0x01:
            recv_exact(conn, 6)
        elif atyp == 0x04:
            recv_exact(conn, 18)
        elif atyp == 0x03:
            length = recv_exact(conn, 1)[0]
            recv_exact(conn, length + 2)
        else:
            raise OSError("socks bind address type rejected")
        conn.settimeout(None)
        return conn
    except Exception:
        conn.close()
        raise


def probe_socks(proxy_host: str, proxy_port: int, timeout: float = 2.0) -> bool:
    try:
        conn = socket.create_connection((proxy_host, proxy_port), timeout=timeout)
        conn.close()
        return True
    except OSError:
        return False


def probe_https_via_socks(proxy_host: str, proxy_port: int, timeout: float = 15.0) -> None:
    raw = socks5_connect(proxy_host, proxy_port, HTTPS_PROBE_HOST, 443, timeout)
    try:
        raw.settimeout(timeout)
        context = ssl.create_default_context()
        tls_conn = context.wrap_socket(raw, server_hostname=HTTPS_PROBE_HOST)
        try:
            request = (
                f"GET {HTTPS_PROBE_PATH} HTTP/1.1\r\n"
                f"Host: {HTTPS_PROBE_HOST}\r\n"
                "Connection: close\r\n\r\n"
            ).encode("ascii")
            tls_conn.sendall(request)
            data = tls_conn.recv(64)
            if not data.startswith(b"HTTP/1."):
                raise OSError("unexpected https probe response")
        finally:
            tls_conn.close()
    except Exception:
        raw.close()
        raise


class GatewayConfig:
    def __init__(
        self,
        lan_ip: str,
        allow_ips: list[str],
        upstream_dns: str,
        socks: str,
        domains: list[str],
        dns_port: int = 53,
        sni_port: int = 443,
        skip_https_probe: bool = False,
        require_socks: bool = True,
    ) -> None:
        self.lan_ip = lan_ip
        self.allow_ips = allow_ips
        self.upstream_dns = upstream_dns
        self.socks = socks
        self.domains = domains
        self.dns_port = dns_port
        self.sni_port = sni_port
        self.skip_https_probe = skip_https_probe
        self.require_socks = require_socks

    def validate(self) -> None:
        lan = parse_ipv4(self.lan_ip)
        if lan is None or not is_lan_or_loopback(lan) or lan.is_unspecified:
            raise ValueError("lan_ip must be a LAN or loopback IPv4 address")
        if not self.allow_ips:
            raise ValueError("at least one allow_ip is required")
        for item in self.allow_ips:
            if parse_ipv4(item) is None:
                raise ValueError("invalid allow_ip")
        upstream = parse_ipv4(self.upstream_dns)
        if upstream is None:
            raise ValueError("upstream_dns must be an IPv4 address")
        if self.upstream_dns == self.lan_ip:
            raise ValueError("upstream_dns must not point to the gateway itself")
        host, port = split_host_port(self.socks, 10808)
        socks_ip = parse_ipv4(host)
        if socks_ip is None or not socks_ip.is_loopback:
            raise ValueError("socks must be a loopback IPv4 address")
        if port <= 0 or port > 65535:
            raise ValueError("invalid socks port")
        if not self.domains:
            raise ValueError("domain list is empty")
        if self.dns_port <= 0 or self.sni_port <= 0:
            raise ValueError("ports must be positive")
        self.socks_host = host
        self.socks_port = port
        self.lan = lan
        self.allow = {str(parse_ipv4(item)) for item in self.allow_ips}


def split_host_port(value: str, default_port: int) -> tuple[str, int]:
    value = value.strip()
    if value.count(":") == 1:
        host, port_s = value.split(":")
        return host, int(port_s)
    return value, default_port


class Gateway:
    def __init__(self, config: GatewayConfig) -> None:
        config.validate()
        self.config = config
        self.matcher = Matcher(config.domains)
        self.stop_event = threading.Event()
        self.ready_vpn = threading.Event()
        self.threads: list[threading.Thread] = []
        self.udp_sock: socket.socket | None = None
        self.dns_tcp_sock: socket.socket | None = None
        self.sni_sock: socket.socket | None = None
        self.active_lock = threading.Lock()
        self.active: set[socket.socket] = set()
        self.inflight = threading.BoundedSemaphore(DNS_MAX_INFLIGHT)
        self.sni_conns = threading.BoundedSemaphore(SNI_MAX_CONNS)
        self.started = False

    def start(self) -> None:
        if self.config.require_socks and not probe_socks(self.config.socks_host, self.config.socks_port):
            raise OSError("socks is not reachable on loopback")
        if self.config.require_socks:
            self.ready_vpn.set()
        if not self.config.skip_https_probe:
            probe_https_via_socks(self.config.socks_host, self.config.socks_port)
            log("https probe through socks succeeded")
        try:
            self.udp_sock = self._bind_udp(self.config.lan_ip, self.config.dns_port)
            self.dns_tcp_sock = self._bind_tcp(self.config.lan_ip, self.config.dns_port)
            self.sni_sock = self._bind_tcp(self.config.lan_ip, self.config.sni_port)
        except OSError:
            self.stop()
            raise
        self.stop_event.clear()
        workers = [
            threading.Thread(target=self._serve_dns_udp, name="dns-udp", daemon=True),
            threading.Thread(target=self._serve_dns_tcp, name="dns-tcp", daemon=True),
            threading.Thread(target=self._serve_sni, name="sni", daemon=True),
            threading.Thread(target=self._watch_socks, name="socks-watch", daemon=True),
        ]
        self.threads = workers
        for thread in workers:
            thread.start()
        self.started = True
        log(
            "ready dns=%s:%d sni=%s:%d socks=%s:%d allow=%s domains=%d"
            % (
                self.config.lan_ip,
                self.config.dns_port,
                self.config.lan_ip,
                self.config.sni_port,
                self.config.socks_host,
                self.config.socks_port,
                ",".join(sorted(self.config.allow)),
                len(self.matcher.domains()),
            )
        )

    def stop(self) -> None:
        was_started = self.started
        self.stop_event.set()
        self.ready_vpn.clear()
        for sock in (self.udp_sock, self.dns_tcp_sock, self.sni_sock):
            if sock is not None:
                try:
                    sock.close()
                except OSError:
                    pass
        self._close_active()
        deadline = time.time() + STOP_WAIT
        for thread in self.threads:
            remaining = max(0.0, deadline - time.time())
            thread.join(remaining)
        self._close_active()
        self.udp_sock = None
        self.dns_tcp_sock = None
        self.sni_sock = None
        self.threads = []
        self.started = False
        if was_started:
            log("stopped")

    def serve_forever(self) -> None:
        try:
            while not self.stop_event.is_set():
                time.sleep(0.2)
        except KeyboardInterrupt:
            log("interrupt")
        finally:
            self.stop()

    def _bind_udp(self, host: str, port: int) -> socket.socket:
        sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        try:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            sock.bind((host, port))
            sock.settimeout(0.5)
            return sock
        except OSError:
            sock.close()
            raise

    def _bind_tcp(self, host: str, port: int) -> socket.socket:
        sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        try:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            sock.bind((host, port))
            sock.listen(128)
            sock.settimeout(0.5)
            return sock
        except OSError:
            sock.close()
            raise

    def _track(self, sock: socket.socket) -> bool:
        with self.active_lock:
            if self.stop_event.is_set():
                try:
                    sock.close()
                except OSError:
                    pass
                return False
            self.active.add(sock)
            return True

    def _untrack(self, sock: socket.socket) -> None:
        with self.active_lock:
            self.active.discard(sock)

    def _close_active(self) -> None:
        with self.active_lock:
            socks = list(self.active)
            self.active.clear()
        for sock in socks:
            try:
                sock.close()
            except OSError:
                pass

    def _allowed_source(self, ip: str) -> bool:
        parsed = parse_ipv4(ip)
        return parsed is not None and str(parsed) in self.config.allow

    def _watch_socks(self) -> None:
        while not self.stop_event.is_set():
            if self.config.require_socks:
                reachable = probe_socks(self.config.socks_host, self.config.socks_port)
                if self.stop_event.is_set():
                    return
                if reachable:
                    if not self.ready_vpn.is_set():
                        log("socks reachable")
                    self.ready_vpn.set()
                else:
                    if self.ready_vpn.is_set():
                        log("socks unreachable; selected domains fail closed")
                    self.ready_vpn.clear()
            self.stop_event.wait(3.0)

    def _serve_dns_udp(self) -> None:
        assert self.udp_sock is not None
        while not self.stop_event.is_set():
            try:
                packet, addr = self.udp_sock.recvfrom(4096)
            except socket.timeout:
                continue
            except OSError:
                if self.stop_event.is_set():
                    return
                continue
            threading.Thread(
                target=self._handle_dns_udp,
                args=(packet, addr),
                name="dns-udp-query",
                daemon=True,
            ).start()

    def _handle_dns_udp(self, packet: bytes, addr: tuple[str, int]) -> None:
        if not self.inflight.acquire(blocking=False):
            return
        try:
            reply = self._dns_reply(packet, addr[0], "udp")
            if reply and self.udp_sock is not None:
                self.udp_sock.sendto(reply, addr)
        except OSError:
            return
        finally:
            self.inflight.release()

    def _serve_dns_tcp(self) -> None:
        assert self.dns_tcp_sock is not None
        while not self.stop_event.is_set():
            try:
                client, addr = self.dns_tcp_sock.accept()
            except socket.timeout:
                continue
            except OSError:
                if self.stop_event.is_set():
                    return
                continue
            threading.Thread(
                target=self._handle_dns_tcp,
                args=(client, addr),
                name="dns-tcp-client",
                daemon=True,
            ).start()

    def _handle_dns_tcp(self, client: socket.socket, addr: tuple[str, int]) -> None:
        if not self._track(client):
            return
        try:
            client.settimeout(DNS_TCP_TIMEOUT)
            if not self.inflight.acquire(blocking=False):
                return
            try:
                header = recv_exact(client, 2)
                length = struct.unpack("!H", header)[0]
                if length == 0 or length > 4096:
                    return
                packet = recv_exact(client, length)
                reply = self._dns_reply(packet, addr[0], "tcp")
                if reply:
                    client.sendall(struct.pack("!H", len(reply)) + reply)
            finally:
                self.inflight.release()
        except OSError:
            return
        finally:
            self._untrack(client)
            try:
                client.close()
            except OSError:
                pass

    def _dns_reply(self, packet: bytes, source_ip: str, network: str) -> bytes:
        if not self._allowed_source(source_ip):
            log(f"dns refused source={source_ip}")
            return dns_rcode_only(packet, RCODE_REFUSED)
        try:
            _, flags, name, qtype, qclass = parse_dns_question(packet)
        except ValueError:
            return dns_rcode_only(packet, RCODE_SERVFAIL)
        if (flags >> 11) & 0x0F:
            return dns_rcode_only(packet, RCODE_NOTIMP)
        if qclass != CLASS_IN:
            return dns_rcode_only(packet, RCODE_REFUSED)
        normalized = normalize_name(name)
        if self.matcher.allowed(normalized):
            if not self.ready_vpn.is_set():
                log(f"dns servfail selected name={normalized} type={qtype}")
                return build_dns_reply(packet, RCODE_SERVFAIL, authoritative=True)
            if qtype == TYPE_A:
                log(f"dns synthetic A name={normalized}")
                rdata = socket.inet_aton(self.config.lan_ip)
                return build_dns_reply(packet, RCODE_NOERROR, [(TYPE_A, rdata)], authoritative=True)
            log(f"dns nodata selected name={normalized} type={qtype}")
            return build_dns_reply(packet, RCODE_NOERROR, authoritative=True)
        try:
            forwarded = self._forward_dns(packet, network)
            log(f"dns forward name={normalized} type={qtype}")
            return forwarded
        except OSError:
            log(f"dns upstream failure name={normalized}")
            return dns_rcode_only(packet, RCODE_SERVFAIL)

    def _forward_dns(self, packet: bytes, network: str) -> bytes:
        upstream = (self.config.upstream_dns, 53)
        if network == "tcp":
            return self._forward_dns_tcp(packet, upstream)
        sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        try:
            sock.settimeout(DNS_UDP_TIMEOUT)
            sock.sendto(packet, upstream)
            reply, _ = sock.recvfrom(4096)
        finally:
            sock.close()
        if len(reply) >= 4 and (reply[2] & 0x02):
            return self._forward_dns_tcp(packet, upstream)
        return reply

    def _forward_dns_tcp(self, packet: bytes, upstream: tuple[str, int]) -> bytes:
        conn = socket.create_connection(upstream, timeout=DNS_TCP_TIMEOUT)
        try:
            conn.settimeout(DNS_TCP_TIMEOUT)
            conn.sendall(struct.pack("!H", len(packet)) + packet)
            header = recv_exact(conn, 2)
            length = struct.unpack("!H", header)[0]
            if length == 0 or length > 65535:
                raise OSError("invalid upstream dns length")
            return recv_exact(conn, length)
        finally:
            conn.close()

    def _serve_sni(self) -> None:
        assert self.sni_sock is not None
        while not self.stop_event.is_set():
            try:
                client, addr = self.sni_sock.accept()
            except socket.timeout:
                continue
            except OSError:
                if self.stop_event.is_set():
                    return
                continue
            threading.Thread(
                target=self._handle_sni,
                args=(client, addr),
                name="sni-client",
                daemon=True,
            ).start()

    def _handle_sni(self, client: socket.socket, addr: tuple[str, int]) -> None:
        if not self._track(client):
            return
        acquired = False
        upstream = None
        try:
            if not self._allowed_source(addr[0]):
                log(f"sni refused source={addr[0]}")
                return
            if not self.sni_conns.acquire(blocking=False):
                log("sni connection limit reached")
                return
            acquired = True
            if not self.ready_vpn.is_set():
                log("sni closed; socks not ready")
                return
            client.settimeout(HELLO_WAIT)
            raw, sni = read_client_hello(client)
            name = normalize_name(sni)
            if not self.matcher.allowed(name):
                log(f"sni rejected name={name}")
                return
            client.settimeout(None)
            log(f"sni forward name={name}")
            upstream = socks5_connect(
                self.config.socks_host,
                self.config.socks_port,
                name,
                443,
                SOCKS_TIMEOUT,
            )
            if not self._track(upstream):
                return
            if self.stop_event.is_set():
                return
            upstream.sendall(raw)
            self._relay(client, upstream)
        except (OSError, ValueError) as exc:
            log(f"sni closed reason={exc.__class__.__name__}")
        finally:
            if acquired:
                self.sni_conns.release()
            self._untrack(client)
            try:
                client.close()
            except OSError:
                pass
            if upstream is not None:
                self._untrack(upstream)
                try:
                    upstream.close()
                except OSError:
                    pass

    def _relay(self, left: socket.socket, right: socket.socket) -> None:
        done = threading.Event()

        def copy_once(dst: socket.socket, src: socket.socket) -> None:
            try:
                src.settimeout(RELAY_IDLE)
                dst.settimeout(RELAY_IDLE)
                while not self.stop_event.is_set():
                    data = src.recv(16384)
                    if not data:
                        break
                    dst.sendall(data)
            except OSError:
                pass
            finally:
                try:
                    dst.shutdown(socket.SHUT_WR)
                except OSError:
                    pass
                done.set()

        first = threading.Thread(target=copy_once, args=(right, left), daemon=True)
        second = threading.Thread(target=copy_once, args=(left, right), daemon=True)
        first.start()
        second.start()
        while first.is_alive() or second.is_alive():
            if self.stop_event.is_set():
                try:
                    left.close()
                except OSError:
                    pass
                try:
                    right.close()
                except OSError:
                    pass
                break
            first.join(0.2)
            second.join(0.2)
        first.join(STOP_WAIT)
        second.join(STOP_WAIT)


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Experimental iOS Gateway prototype for a-Shell mini")
    parser.add_argument("--lan-ip", required=True, help="LAN IPv4 of this iPhone")
    parser.add_argument("--allow-ip", action="append", required=True, help="Allowed client IPv4; repeat for several hosts")
    parser.add_argument("--upstream-dns", required=True, help="Regular LAN DNS IPv4")
    parser.add_argument("--socks", default="127.0.0.1:10808", help="Loopback SOCKS5 of Happ")
    parser.add_argument("--profile", help="Path to youtube.json; defaults to the repository profile")
    parser.add_argument("--dns-port", type=int, default=53)
    parser.add_argument("--sni-port", type=int, default=443)
    parser.add_argument("--skip-https-probe", action="store_true")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_arg_parser().parse_args(argv)
    log("experimental prototype; iOS support is not claimed")
    try:
        profile_name, domains, source = load_youtube_profile(args.profile)
        log(f"profile={profile_name} source={source} domains={len(domains)}")
        config = GatewayConfig(
            lan_ip=args.lan_ip,
            allow_ips=args.allow_ip,
            upstream_dns=args.upstream_dns,
            socks=args.socks,
            domains=domains,
            dns_port=args.dns_port,
            sni_port=args.sni_port,
            skip_https_probe=args.skip_https_probe,
        )
        gateway = Gateway(config)
    except (OSError, ValueError, FileNotFoundError, json.JSONDecodeError) as exc:
        log(f"start failed: {exc}")
        return 1

    def handle_signal(signum: int, _frame: object) -> None:
        log(f"signal {signum}")
        gateway.stop_event.set()

    signal.signal(signal.SIGINT, handle_signal)
    if hasattr(signal, "SIGTERM"):
        signal.signal(signal.SIGTERM, handle_signal)
    try:
        gateway.start()
    except (OSError, ValueError) as exc:
        log(f"start failed: {exc}")
        gateway.stop()
        return 1
    gateway.serve_forever()
    return 0


if __name__ == "__main__":
    sys.exit(main())
