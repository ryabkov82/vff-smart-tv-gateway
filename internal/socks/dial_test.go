package socks

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestDialRequiresAuthAndForwards(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 3)
		_, _ = io.ReadFull(c, buf)
		_, _ = c.Write([]byte{0x05, 0x02})
		hdr := make([]byte, 2)
		_, _ = io.ReadFull(c, hdr)
		ulen := int(hdr[1])
		user := make([]byte, ulen+1)
		_, _ = io.ReadFull(c, user)
		plen := int(user[ulen])
		pass := make([]byte, plen)
		_, _ = io.ReadFull(c, pass)
		_, _ = c.Write([]byte{0x01, 0x00})
		req := make([]byte, 5)
		_, _ = io.ReadFull(c, req)
		host := make([]byte, int(req[4])+2)
		_, _ = io.ReadFull(c, host)
		_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 1})
		_, _ = c.Write([]byte("ok"))
	}()
	d := Dialer{Proxy: ln.Addr().String(), User: "u", Pass: "p", Timeout: 2 * time.Second}
	conn, err := d.DialTCP("example.test", 443)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	buf := make([]byte, 2)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ok" {
		t.Fatalf("got %q", buf)
	}
}
