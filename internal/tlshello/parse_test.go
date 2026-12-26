package tlshello

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

func TestParseClientHelloAndFragmentation(t *testing.T) {
	raw := captureHello(t, "www.youtube.com")
	sni, done, err := parseSNI(raw)
	if err != nil || !done || sni != "www.youtube.com" {
		t.Fatalf("sni=%q done=%v err=%v", sni, done, err)
	}
	r, w := net.Pipe()
	defer r.Close()
	go func() {
		_, _ = w.Write(raw[:10])
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write(raw[10:])
		_ = w.Close()
	}()
	got, name, err := ReadClientHello(r)
	if err != nil {
		t.Fatal(err)
	}
	if name != "www.youtube.com" {
		t.Fatalf("fragmented sni=%q", name)
	}
	if !bytes.Equal(got, raw[:len(got)]) && len(got) < len(raw) {
		t.Fatal("raw hello truncated unexpectedly")
	}
}

func TestRejectNonTLS(t *testing.T) {
	_, _, err := ReadClientHello(bytes.NewReader([]byte("GET / HTTP/1.1\r\n")))
	if err == nil {
		t.Fatal("expected rejection")
	}
}

func TestClientHelloSplitAcrossTLSRecords(t *testing.T) {
	raw := captureHello(t, "www.youtube.com")
	split := splitHelloAcrossRecords(t, raw)
	sni, done, err := parseSNI(split)
	if err != nil || !done || sni != "www.youtube.com" {
		t.Fatalf("record-split sni=%q done=%v err=%v", sni, done, err)
	}
	got, name, err := ReadClientHello(bytes.NewReader(split))
	if err != nil {
		t.Fatal(err)
	}
	if name != "www.youtube.com" {
		t.Fatalf("record-split read sni=%q", name)
	}
	if !bytes.Equal(got, split[:len(got)]) {
		t.Fatal("raw record-split hello was modified")
	}

	r, w := net.Pipe()
	defer r.Close()
	go func() {
		_, _ = w.Write(split[:7])
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write(split[7:])
		_ = w.Close()
	}()
	got, name, err = ReadClientHello(r)
	if err != nil {
		t.Fatal(err)
	}
	if name != "www.youtube.com" {
		t.Fatalf("tcp+record fragmented sni=%q", name)
	}
	if !bytes.HasPrefix(split, got) && !bytes.Equal(got, split[:len(got)]) {
		t.Fatal("fragmented raw hello truncated unexpectedly")
	}
}

func TestRejectOversizedAndIncompleteRecordSplit(t *testing.T) {
	raw := captureHello(t, "www.youtube.com")
	split := splitHelloAcrossRecords(t, raw)
	if _, _, err := ReadClientHello(bytes.NewReader(split[:len(split)/2])); err == nil {
		t.Fatal("incomplete record-split hello must fail")
	}
	huge := make([]byte, MaxHello+8)
	copy(huge, split)
	huge[3] = 0xff
	huge[4] = 0xff
	if _, _, err := parseSNI(huge); err == nil {
		t.Fatal("oversized record must be rejected")
	}
}

func splitHelloAcrossRecords(t *testing.T, raw []byte) []byte {
	t.Helper()
	if len(raw) < 10 || raw[0] != 0x16 {
		t.Fatalf("unexpected hello %d", len(raw))
	}
	recLen := int(raw[3])<<8 | int(raw[4])
	if 5+recLen > len(raw) || recLen < 8 {
		t.Fatalf("hello record length %d", recLen)
	}
	payload := raw[5 : 5+recLen]
	mid := len(payload) / 2
	if mid < 4 {
		mid = 4
	}
	out := make([]byte, 0, len(raw)+5)
	out = appendRecord(out, raw[:3], payload[:mid])
	out = appendRecord(out, raw[:3], payload[mid:])
	out = append(out, raw[5+recLen:]...)
	return out
}

func appendRecord(dst, header, payload []byte) []byte {
	dst = append(dst, header...)
	dst = append(dst, byte(len(payload)>>8), byte(len(payload)))
	return append(dst, payload...)
}

func captureHello(t *testing.T, serverName string) []byte {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- nil
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 4096)
		n, _ := c.Read(buf)
		done <- append([]byte(nil), buf[:n]...)
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cli := tls.Client(c, &tls.Config{ServerName: serverName, InsecureSkipVerify: true})
	_ = cli.Handshake()
	_ = c.Close()
	raw := <-done
	if len(raw) == 0 {
		t.Fatal("no client hello captured")
	}
	return raw
}

var _ = io.EOF
