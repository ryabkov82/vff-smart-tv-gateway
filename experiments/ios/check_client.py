#!/usr/bin/env python3
"""Client checks for the experimental iOS Gateway.

Run from Windows first, then repeat DNS/HTTPS checks after the TV is pointed
at the iPhone. The script uses only the Python standard library.
"""

from __future__ import annotations

import argparse
import socket
import ssl
import struct
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import gateway


def dns_query(server: str, port: int, name: str, qtype: int, timeout: float = 3.0) -> bytes:
    packet = struct.pack("!HHHHHH", 0xBEEF, 0x0100, 1, 0, 0, 0)
    packet += gateway.encode_dns_name(name) + struct.pack("!HH", qtype, gateway.CLASS_IN)
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        sock.settimeout(timeout)
        sock.sendto(packet, (server, port))
        reply, _ = sock.recvfrom(4096)
        return reply
    finally:
        sock.close()


def first_a(reply: bytes) -> str | None:
    if len(reply) < 12:
        return None
    ancount = struct.unpack("!H", reply[6:8])[0]
    if ancount < 1:
        return None
    _, offset = gateway.decode_dns_name(reply, 12)
    offset += 4
    for _ in range(ancount):
        _, offset = gateway.decode_dns_name(reply, offset)
        rtype, _, _, rdlen = struct.unpack("!HHIH", reply[offset : offset + 10])
        offset += 10
        rdata = reply[offset : offset + rdlen]
        offset += rdlen
        if rtype == gateway.TYPE_A and rdlen == 4:
            return socket.inet_ntoa(rdata)
    return None


def https_via_gateway(gateway_ip: str, port: int, server_name: str, timeout: float = 15.0) -> tuple[str, str]:
    raw = socket.create_connection((gateway_ip, port), timeout=timeout)
    try:
        raw.settimeout(timeout)
        context = ssl.create_default_context()
        tls_conn = context.wrap_socket(raw, server_hostname=server_name)
        try:
            request = (
                f"GET / HTTP/1.1\r\nHost: {server_name}\r\nConnection: close\r\n\r\n"
            ).encode("ascii")
            tls_conn.sendall(request)
            data = tls_conn.recv(128)
            status = data.split(b"\r\n", 1)[0].decode("latin1", "replace")
            cipher = tls_conn.cipher()[0] if tls_conn.cipher() else ""
            return status, cipher
        finally:
            tls_conn.close()
    except Exception:
        raw.close()
        raise


def expect(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(f"FAIL {message}")
    print(f"OK   {message}")


def main() -> int:
    parser = argparse.ArgumentParser(description="Windows/LAN checks for the experimental iOS Gateway")
    parser.add_argument("--gateway-ip", required=True)
    parser.add_argument("--dns-port", type=int, default=53)
    parser.add_argument("--sni-port", type=int, default=443)
    parser.add_argument("--selected", default="www.youtube.com")
    parser.add_argument("--foreign", default="example.com")
    args = parser.parse_args()

    selected = dns_query(args.gateway_ip, args.dns_port, args.selected, gateway.TYPE_A)
    expect((selected[3] & 0x0F) == 0, f"selected DNS rcode=0 for {args.selected}")
    expect(first_a(selected) == args.gateway_ip, f"selected A is gateway IP for {args.selected}")

    aaaa = dns_query(args.gateway_ip, args.dns_port, args.selected, gateway.TYPE_AAAA)
    expect((aaaa[3] & 0x0F) == 0, "selected AAAA is NODATA")
    expect(struct.unpack("!H", aaaa[6:8])[0] == 0, "selected AAAA has no answers")

    foreign = dns_query(args.gateway_ip, args.dns_port, args.foreign, gateway.TYPE_A)
    expect((foreign[3] & 0x0F) == 0, f"foreign DNS forwarded for {args.foreign}")
    foreign_a = first_a(foreign)
    expect(foreign_a is not None and foreign_a != args.gateway_ip, f"foreign A is not gateway IP ({foreign_a})")

    status, cipher = https_via_gateway(args.gateway_ip, args.sni_port, args.selected)
    expect(status.startswith("HTTP/1."), f"HTTPS through SNI proxy: {status}; cipher={cipher}")

    rejected = False
    try:
        https_via_gateway(args.gateway_ip, args.sni_port, args.foreign, timeout=5.0)
    except OSError:
        rejected = True
    expect(rejected, f"foreign SNI {args.foreign} is rejected")
    print("Windows/LAN checks passed. iOS support is not claimed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
