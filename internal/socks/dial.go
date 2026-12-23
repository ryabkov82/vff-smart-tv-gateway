package socks

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"
)

type Dialer struct {
	Proxy   string
	User    string
	Pass    string
	Timeout time.Duration
}

func (d Dialer) DialTCP(host string, port int) (net.Conn, error) {
	if host == "" || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid destination")
	}
	timeout := d.Timeout
	if timeout == 0 {
		timeout = 12 * time.Second
	}
	conn, err := net.DialTimeout("tcp", d.Proxy, timeout)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := handshake(conn, d.User, d.Pass, host, port); err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func handshake(conn net.Conn, user, pass, host string, port int) error {
	if _, err := conn.Write([]byte{0x05, 0x01, 0x02}); err != nil {
		return err
	}
	var meth [2]byte
	if _, err := io.ReadFull(conn, meth[:]); err != nil {
		return err
	}
	if meth[0] != 0x05 || meth[1] != 0x02 {
		return fmt.Errorf("socks auth method rejected")
	}
	if len(user) > 255 || len(pass) > 255 {
		return fmt.Errorf("socks credentials too long")
	}
	auth := []byte{0x01, byte(len(user))}
	auth = append(auth, user...)
	auth = append(auth, byte(len(pass)))
	auth = append(auth, pass...)
	if _, err := conn.Write(auth); err != nil {
		return err
	}
	var aresp [2]byte
	if _, err := io.ReadFull(conn, aresp[:]); err != nil {
		return err
	}
	if aresp[1] != 0x00 {
		return fmt.Errorf("socks authentication failed")
	}
	if len(host) > 255 {
		return fmt.Errorf("destination host too long")
	}
	req := []byte{0x05, 0x01, 0x00, 0x03, byte(len(host))}
	req = append(req, host...)
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], uint16(port))
	req = append(req, p[:]...)
	if _, err := conn.Write(req); err != nil {
		return err
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return err
	}
	if hdr[1] != 0x00 {
		return fmt.Errorf("socks connect failed")
	}
	switch hdr[3] {
	case 0x01:
		_, err := io.CopyN(io.Discard, conn, 6)
		return err
	case 0x04:
		_, err := io.CopyN(io.Discard, conn, 18)
		return err
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return err
		}
		_, err := io.CopyN(io.Discard, conn, int64(l[0])+2)
		return err
	default:
		return fmt.Errorf("socks bind address type rejected")
	}
}
