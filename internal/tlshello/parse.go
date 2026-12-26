package tlshello

import (
	"encoding/binary"
	"fmt"
	"io"
)

const MaxHello = 16 << 10

// ReadClientHello reads a possibly fragmented TLS ClientHello and returns
// the raw bytes plus SNI. The bytes must be replayed unchanged.
func ReadClientHello(r io.Reader) ([]byte, string, error) {
	var buf []byte
	tmp := make([]byte, 1024)
	for len(buf) < MaxHello {
		n, err := r.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if sni, done, perr := parseSNI(buf); done || perr != nil {
				if perr != nil {
					return buf, "", perr
				}
				return buf, sni, nil
			}
		}
		if err != nil {
			if len(buf) == 0 {
				return nil, "", err
			}
			return buf, "", fmt.Errorf("incomplete client hello")
		}
	}
	return buf, "", fmt.Errorf("client hello too large")
}

func parseSNI(buf []byte) (string, bool, error) {
	var handshake []byte
	off := 0
	for {
		if len(buf) < off+5 {
			return "", false, nil
		}
		if buf[off] != 0x16 {
			return "", true, fmt.Errorf("not a tls handshake record")
		}
		recLen := int(binary.BigEndian.Uint16(buf[off+3 : off+5]))
		if recLen <= 0 || recLen > MaxHello {
			return "", true, fmt.Errorf("invalid tls record length")
		}
		if len(buf) < off+5+recLen {
			// The current TLS record is fragmented across TCP reads.
			return "", false, nil
		}
		handshake = append(handshake, buf[off+5:off+5+recLen]...)
		if len(handshake) > MaxHello {
			return "", true, fmt.Errorf("client hello too large")
		}
		off += 5 + recLen
		if len(handshake) < 4 {
			continue
		}
		if handshake[0] != 0x01 {
			return "", true, fmt.Errorf("not a client hello")
		}
		hsLen := int(handshake[1])<<16 | int(handshake[2])<<8 | int(handshake[3])
		if hsLen < 34 || hsLen > MaxHello {
			return "", true, fmt.Errorf("invalid client hello length")
		}
		if len(handshake) < 4+hsLen {
			// ClientHello payload continues in the next TLS record.
			continue
		}
		sni, err := sniFromHello(handshake[4 : 4+hsLen])
		return sni, true, err
	}
}

func sniFromHello(body []byte) (string, error) {
	if len(body) < 34 {
		return "", fmt.Errorf("short client hello body")
	}
	p := 34
	if p >= len(body) {
		return "", fmt.Errorf("missing session id")
	}
	sidLen := int(body[p])
	p++
	p += sidLen
	if p+2 > len(body) {
		return "", fmt.Errorf("missing cipher suites")
	}
	csLen := int(binary.BigEndian.Uint16(body[p : p+2]))
	p += 2 + csLen
	if p >= len(body) {
		return "", fmt.Errorf("missing compression")
	}
	compLen := int(body[p])
	p++
	p += compLen
	if p == len(body) {
		return "", fmt.Errorf("sni missing")
	}
	if p+2 > len(body) {
		return "", fmt.Errorf("missing extensions")
	}
	extLen := int(binary.BigEndian.Uint16(body[p : p+2]))
	p += 2
	end := p + extLen
	if end > len(body) {
		return "", fmt.Errorf("truncated extensions")
	}
	for p+4 <= end {
		typ := binary.BigEndian.Uint16(body[p : p+2])
		l := int(binary.BigEndian.Uint16(body[p+2 : p+4]))
		p += 4
		if p+l > end {
			return "", fmt.Errorf("truncated extension")
		}
		if typ == 0 {
			return parseSNIExt(body[p : p+l])
		}
		p += l
	}
	return "", fmt.Errorf("sni missing")
}

func parseSNIExt(ext []byte) (string, error) {
	if len(ext) < 5 {
		return "", fmt.Errorf("short sni extension")
	}
	listLen := int(binary.BigEndian.Uint16(ext[0:2]))
	if listLen+2 > len(ext) {
		return "", fmt.Errorf("truncated sni list")
	}
	p := 2
	end := 2 + listLen
	for p+3 <= end {
		nameType := ext[p]
		nlen := int(binary.BigEndian.Uint16(ext[p+1 : p+3]))
		p += 3
		if p+nlen > end {
			return "", fmt.Errorf("truncated sni name")
		}
		if nameType == 0 {
			name := string(ext[p : p+nlen])
			if name == "" {
				return "", fmt.Errorf("empty sni")
			}
			return name, nil
		}
		p += nlen
	}
	return "", fmt.Errorf("sni missing")
}
