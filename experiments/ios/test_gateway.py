#!/usr/bin/env python3
"""Local tests for the experimental iOS Gateway prototype."""

from __future__ import annotations

import json
import socket
import ssl
import struct
import sys
import threading
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import gateway


ROOT = Path(__file__).resolve().parents[2]
PROFILE = ROOT / "profiles" / "youtube.json"


def free_tcp_port() -> int:
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    sock.bind(("127.0.0.1", 0))
    port = sock.getsockname()[1]
    sock.close()
    return port


def free_dns_port() -> int:
    for _ in range(20):
        udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        udp.bind(("127.0.0.1", 0))
        port = udp.getsockname()[1]
        udp.close()
        tcp = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        try:
            tcp.bind(("127.0.0.1", port))
        except OSError:
            tcp.close()
            continue
        tcp.close()
        return port
    raise RuntimeError("no free dns port")


def dns_query_packet(name: str, qtype: int, msg_id: int = 0x1234) -> bytes:
    header = struct.pack("!HHHHHH", msg_id, 0x0100, 1, 0, 0, 0)
    return header + gateway.encode_dns_name(name) + struct.pack("!HH", qtype, gateway.CLASS_IN)


def udp_exchange(port: int, packet: bytes, timeout: float = 2.0) -> bytes:
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        sock.settimeout(timeout)
        sock.sendto(packet, ("127.0.0.1", port))
        reply, _ = sock.recvfrom(4096)
        return reply
    finally:
        sock.close()


def tcp_dns_exchange(port: int, packet: bytes, timeout: float = 2.0) -> bytes:
    conn = socket.create_connection(("127.0.0.1", port), timeout=timeout)
    try:
        conn.settimeout(timeout)
        conn.sendall(struct.pack("!H", len(packet)) + packet)
        header = gateway.recv_exact(conn, 2)
        length = struct.unpack("!H", header)[0]
        return gateway.recv_exact(conn, length)
    finally:
        conn.close()


def parse_rcode(reply: bytes) -> int:
    return reply[3] & 0x0F


def parse_a_answer(reply: bytes) -> str | None:
    if len(reply) < 12:
        return None
    ancount = struct.unpack("!H", reply[6:8])[0]
    if ancount < 1:
        return None
    _, offset = gateway.decode_dns_name(reply, 12)
    offset += 4
    _, offset = gateway.decode_dns_name(reply, offset)
    rtype, _, _, rdlen = struct.unpack("!HHIH", reply[offset : offset + 10])
    offset += 10
    if rtype != gateway.TYPE_A or rdlen != 4:
        return None
    return socket.inet_ntoa(reply[offset : offset + 4])


def capture_hello(server_name: str) -> bytes:
    listener = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    listener.bind(("127.0.0.1", 0))
    listener.listen(1)
    captured: list[bytes] = []

    def accept_once() -> None:
        conn, _ = listener.accept()
        try:
            conn.settimeout(2.0)
            captured.append(conn.recv(4096))
        finally:
            conn.close()

    thread = threading.Thread(target=accept_once, daemon=True)
    thread.start()
    raw = socket.create_connection(listener.getsockname(), timeout=2.0)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    context.check_hostname = False
    context.verify_mode = ssl.CERT_NONE
    tls_conn = context.wrap_socket(raw, server_hostname=server_name, do_handshake_on_connect=False)
    try:
        tls_conn.do_handshake()
    except ssl.SSLError:
        pass
    finally:
        tls_conn.close()
        listener.close()
    thread.join(2.0)
    if not captured or not captured[0]:
        raise RuntimeError("no client hello captured")
    return captured[0]


class FakeUpstream:
    def __init__(self) -> None:
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.settimeout(0.2)
        self.port = self.sock.getsockname()[1]
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self._serve, daemon=True)
        self.thread.start()

    def close(self) -> None:
        self.stop.set()
        self.sock.close()
        self.thread.join(1.0)

    def _serve(self) -> None:
        while not self.stop.is_set():
            try:
                packet, addr = self.sock.recvfrom(4096)
            except socket.timeout:
                continue
            except OSError:
                return
            try:
                msg_id, flags, name, qtype, qclass = gateway.parse_dns_question(packet)
            except ValueError:
                continue
            answers = []
            if qtype == gateway.TYPE_A:
                answers.append((gateway.TYPE_A, socket.inet_aton("203.0.113.10")))
            reply = gateway.build_dns_reply(packet, gateway.RCODE_NOERROR, answers)
            self.sock.sendto(reply, addr)
            _ = (msg_id, flags, name, qclass)


class FakeSocks:
    def __init__(self, backend_port: int | None = None) -> None:
        self.backend_port = backend_port
        self.listener = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.listener.bind(("127.0.0.1", 0))
        self.listener.listen(16)
        self.listener.settimeout(0.2)
        self.port = self.listener.getsockname()[1]
        self.stop = threading.Event()
        self.seen_hosts: list[str] = []
        self.thread = threading.Thread(target=self._serve, daemon=True)
        self.thread.start()

    def close(self) -> None:
        self.stop.set()
        try:
            self.listener.close()
        except OSError:
            pass
        self.thread.join(1.0)

    def _serve(self) -> None:
        while not self.stop.is_set():
            try:
                client, _ = self.listener.accept()
            except socket.timeout:
                continue
            except OSError:
                return
            threading.Thread(target=self._handle, args=(client,), daemon=True).start()

    def _handle(self, client: socket.socket) -> None:
        upstream = None
        try:
            client.settimeout(3.0)
            greeting = gateway.recv_exact(client, 3)
            if greeting != b"\x05\x01\x00":
                return
            client.sendall(b"\x05\x00")
            header = gateway.recv_exact(client, 5)
            host_len = header[4]
            host = gateway.recv_exact(client, host_len).decode("ascii")
            port = struct.unpack("!H", gateway.recv_exact(client, 2))[0]
            self.seen_hosts.append(host)
            client.sendall(b"\x05\x00\x00\x01\x7f\x00\x00\x01\x00\x01")
            if self.backend_port is None:
                return
            upstream = socket.create_connection(("127.0.0.1", self.backend_port), timeout=3.0)
            client.settimeout(None)
            upstream.settimeout(None)
            self._pipe(client, upstream)
        except OSError:
            return
        finally:
            try:
                client.close()
            except OSError:
                pass
            if upstream is not None:
                try:
                    upstream.close()
                except OSError:
                    pass

    def _pipe(self, left: socket.socket, right: socket.socket) -> None:
        def copy_once(dst: socket.socket, src: socket.socket) -> None:
            try:
                while True:
                    data = src.recv(4096)
                    if not data:
                        break
                    dst.sendall(data)
            except OSError:
                pass

        first = threading.Thread(target=copy_once, args=(right, left), daemon=True)
        second = threading.Thread(target=copy_once, args=(left, right), daemon=True)
        first.start()
        second.start()
        first.join(3.0)
        second.join(3.0)


class MatcherTests(unittest.TestCase):
    def test_label_boundary(self) -> None:
        matcher = gateway.Matcher(["YouTube.com.", "googlevideo.com"])
        cases = {
            "youtube.com": True,
            "www.youtube.com": True,
            "WWW.YOUTUBE.COM.": True,
            "notyoutube.com": False,
            "youtube.com.evil.test": False,
            "r1.googlevideo.com": True,
            "example.com": False,
            "1.2.3.4": False,
            "": False,
        }
        for name, want in cases.items():
            self.assertEqual(matcher.allowed(name), want, name)

    def test_builtin_profile_matches_repository(self) -> None:
        data = json.loads(PROFILE.read_text(encoding="utf-8"))
        self.assertEqual(list(gateway.BUILTIN_YOUTUBE_DOMAINS), data["domains"])
        name, domains, source = gateway.load_youtube_profile(str(PROFILE))
        self.assertEqual(name, "youtube")
        self.assertEqual(domains, data["domains"])
        self.assertTrue(source.endswith("youtube.json"))


class HelloTests(unittest.TestCase):
    def test_parse_and_fragmentation(self) -> None:
        raw = capture_hello("www.youtube.com")
        sni, done, err = gateway.parse_sni(raw)
        self.assertIsNone(err)
        self.assertTrue(done)
        self.assertEqual(sni, "www.youtube.com")

        left, right = socket.socketpair()
        try:
            def writer() -> None:
                right.sendall(raw[:10])
                time.sleep(0.02)
                right.sendall(raw[10:])
                right.close()

            thread = threading.Thread(target=writer, daemon=True)
            thread.start()
            left.settimeout(2.0)
            got, name = gateway.read_client_hello(left)
            self.assertEqual(name, "www.youtube.com")
            self.assertTrue(got.startswith(raw[:10]))
            thread.join(1.0)
        finally:
            left.close()
            right.close()

    def test_reject_non_tls(self) -> None:
        left, right = socket.socketpair()
        try:
            right.sendall(b"GET / HTTP/1.1\r\n")
            right.close()
            left.settimeout(2.0)
            with self.assertRaises(ValueError):
                gateway.read_client_hello(left)
        finally:
            left.close()
            right.close()


class GatewayTests(unittest.TestCase):
    def setUp(self) -> None:
        self.upstream = FakeUpstream()
        self.backend = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.backend.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.backend.bind(("127.0.0.1", 0))
        self.backend.listen(8)
        self.backend.settimeout(2.0)
        self.backend_port = self.backend.getsockname()[1]
        self.socks = FakeSocks(self.backend_port)
        self.dns_port = free_dns_port()
        self.sni_port = free_tcp_port()
        _, domains, _ = gateway.load_youtube_profile(str(PROFILE))
        self.gateway = gateway.Gateway(
            gateway.GatewayConfig(
                lan_ip="127.0.0.1",
                allow_ips=["127.0.0.1"],
                upstream_dns="127.0.0.2",
                socks=f"127.0.0.1:{self.socks.port}",
                domains=domains,
                dns_port=self.dns_port,
                sni_port=self.sni_port,
                skip_https_probe=True,
            )
        )
        # Fake upstream listens on a high port; patch forward target after start via monkeypatch.
        self._orig_forward = self.gateway._forward_dns

        def forward(packet: bytes, network: str) -> bytes:
            sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            try:
                sock.settimeout(2.0)
                sock.sendto(packet, ("127.0.0.1", self.upstream.port))
                reply, _ = sock.recvfrom(4096)
                return reply
            finally:
                sock.close()

        self.gateway._forward_dns = forward  # type: ignore[method-assign]
        self.gateway.start()

    def tearDown(self) -> None:
        self.gateway.stop()
        self.socks.close()
        self.upstream.close()
        self.backend.close()

    def test_selected_dns_and_forward(self) -> None:
        reply = udp_exchange(self.dns_port, dns_query_packet("www.youtube.com.", gateway.TYPE_A))
        self.assertEqual(parse_rcode(reply), gateway.RCODE_NOERROR)
        self.assertEqual(parse_a_answer(reply), "127.0.0.1")

        aaaa = tcp_dns_exchange(self.dns_port, dns_query_packet("www.youtube.com.", gateway.TYPE_AAAA))
        self.assertEqual(parse_rcode(aaaa), gateway.RCODE_NOERROR)
        self.assertEqual(struct.unpack("!H", aaaa[6:8])[0], 0)

        https = udp_exchange(self.dns_port, dns_query_packet("youtube.com.", gateway.TYPE_HTTPS))
        self.assertEqual(parse_rcode(https), gateway.RCODE_NOERROR)
        self.assertEqual(struct.unpack("!H", https[6:8])[0], 0)

        forwarded = udp_exchange(self.dns_port, dns_query_packet("example.com.", gateway.TYPE_A))
        self.assertEqual(parse_a_answer(forwarded), "203.0.113.10")

    def test_foreign_dns_refused(self) -> None:
        self.gateway.config.allow = {"127.0.0.2"}
        reply = udp_exchange(self.dns_port, dns_query_packet("www.youtube.com.", gateway.TYPE_A))
        self.assertEqual(parse_rcode(reply), gateway.RCODE_REFUSED)

    def test_sni_forward_and_foreign_rejected(self) -> None:
        received: list[bytes] = []

        def backend_once() -> None:
            conn, _ = self.backend.accept()
            try:
                conn.settimeout(2.0)
                received.append(conn.recv(4096))
                conn.sendall(b"ok")
            finally:
                conn.close()

        thread = threading.Thread(target=backend_once, daemon=True)
        thread.start()

        foreign = capture_hello("evil.test")
        client = socket.create_connection(("127.0.0.1", self.sni_port), timeout=2.0)
        client.sendall(foreign)
        client.settimeout(0.5)
        with self.assertRaises(OSError):
            data = client.recv(16)
            if data == b"":
                raise OSError("closed")
        client.close()

        hello = capture_hello("www.youtube.com")
        client = socket.create_connection(("127.0.0.1", self.sni_port), timeout=2.0)
        try:
            client.sendall(hello)
            client.settimeout(2.0)
            self.assertEqual(client.recv(16), b"ok")
        finally:
            client.close()
        thread.join(2.0)
        self.assertTrue(received)
        sni, done, err = gateway.parse_sni(received[0])
        self.assertIsNone(err)
        self.assertTrue(done)
        self.assertEqual(sni, "www.youtube.com")
        self.assertIn("www.youtube.com", self.socks.seen_hosts)
        self.assertNotIn("evil.test", self.socks.seen_hosts)

    def test_stop_closes_active_relay(self) -> None:
        accepted = threading.Event()

        def backend_hold() -> None:
            conn, _ = self.backend.accept()
            accepted.set()
            try:
                conn.settimeout(3.0)
                while True:
                    data = conn.recv(4096)
                    if not data:
                        break
            except OSError:
                pass
            finally:
                conn.close()

        thread = threading.Thread(target=backend_hold, daemon=True)
        thread.start()
        hello = capture_hello("www.youtube.com")
        client = socket.create_connection(("127.0.0.1", self.sni_port), timeout=2.0)
        try:
            client.sendall(hello)
            self.assertTrue(accepted.wait(2.0))
            self.gateway.stop()
            client.settimeout(1.0)
            with self.assertRaises(OSError):
                data = client.recv(16)
                if data == b"":
                    raise OSError("closed")
        finally:
            client.close()
        thread.join(2.0)

    def test_stop_releases_ports(self) -> None:
        self.gateway.stop()
        dns = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        sni = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        try:
            dns.bind(("127.0.0.1", self.dns_port))
            sni.bind(("127.0.0.1", self.sni_port))
            udp.bind(("127.0.0.1", self.dns_port))
        finally:
            dns.close()
            sni.close()
            udp.close()


class NegativeStartTests(unittest.TestCase):
    def test_busy_udp_port_fails_and_releases_tcp(self) -> None:
        port = free_dns_port()
        holder = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        holder.bind(("127.0.0.1", port))
        socks = FakeSocks()
        try:
            gw = gateway.Gateway(
                gateway.GatewayConfig(
                    lan_ip="127.0.0.1",
                    allow_ips=["127.0.0.1"],
                    upstream_dns="127.0.0.2",
                    socks=f"127.0.0.1:{socks.port}",
                    domains=["youtube.com"],
                    dns_port=port,
                    sni_port=free_tcp_port(),
                    skip_https_probe=True,
                )
            )
            with self.assertRaises(OSError):
                gw.start()
            tcp = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
            try:
                tcp.bind(("127.0.0.1", port))
            finally:
                tcp.close()
        finally:
            holder.close()
            socks.close()

    def test_socks_down_fail_closed(self) -> None:
        dns_port = free_dns_port()
        sni_port = free_tcp_port()
        gw = gateway.Gateway(
            gateway.GatewayConfig(
                lan_ip="127.0.0.1",
                allow_ips=["127.0.0.1"],
                upstream_dns="127.0.0.2",
                socks="127.0.0.1:1",
                domains=["youtube.com"],
                dns_port=dns_port,
                sni_port=sni_port,
                skip_https_probe=True,
            )
        )
        with self.assertRaises(OSError):
            gw.start()

    def test_selected_dns_servfail_when_socks_drops(self) -> None:
        socks = FakeSocks()
        dns_port = free_dns_port()
        gw = gateway.Gateway(
            gateway.GatewayConfig(
                lan_ip="127.0.0.1",
                allow_ips=["127.0.0.1"],
                upstream_dns="127.0.0.2",
                socks=f"127.0.0.1:{socks.port}",
                domains=["youtube.com"],
                dns_port=dns_port,
                sni_port=free_tcp_port(),
                skip_https_probe=True,
            )
        )
        gw.start()
        try:
            socks.close()
            gw.ready_vpn.clear()
            reply = udp_exchange(dns_port, dns_query_packet("youtube.com.", gateway.TYPE_A))
            self.assertEqual(parse_rcode(reply), gateway.RCODE_SERVFAIL)
        finally:
            gw.stop()


if __name__ == "__main__":
    unittest.main()
