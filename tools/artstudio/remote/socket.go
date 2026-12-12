package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type deviceSocket struct {
	token  string
	cancel context.CancelFunc
}

// The art socket serializes commands and their acknowledgements. Pairing and
// full document snapshots use the same HTTP server. Tokens travel in messages.
func (h *Host) artSocket(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || r.Header.Get("Sec-WebSocket-Version") != "13" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "websocket upgrade required", http.StatusBadRequest)
		return
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decoded) != 16 {
		http.Error(w, "invalid websocket key", http.StatusBadRequest)
		return
	}
	upgrade := false
	for v := range strings.SplitSeq(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(v), "upgrade") {
			upgrade = true
		}
	}
	if !upgrade {
		http.Error(w, "missing connection upgrade", http.StatusBadRequest)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "websocket unavailable", http.StatusServiceUnavailable)
		return
	}
	h.mu.Lock()
	if h.sockets == nil {
		h.sockets = make(map[net.Conn]*deviceSocket)
	}
	if len(h.sockets) >= 32 {
		h.mu.Unlock()
		http.Error(w, "connection capacity reached", http.StatusServiceUnavailable)
		return
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		h.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	socket := &deviceSocket{cancel: cancel}
	h.sockets[conn] = socket
	h.mu.Unlock()
	defer func() { cancel(); conn.Close(); h.mu.Lock(); delete(h.sockets, conn); h.mu.Unlock() }()
	hash := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(hash[:]) + "\r\n\r\n"); err != nil || rw.Flush() != nil {
		return
	}
	var token string
	for {
		raw, err := artSocketMessage(rw, conn)
		if err != nil {
			return
		}
		if token == "" {
			var hello struct {
				SessionID string `json:"sessionId"`
			}
			if json.Unmarshal(raw, &hello) != nil {
				return
			}
			h.mu.Lock()
			dev := h.devices[hello.SessionID]
			ok := dev != nil && !dev.Revoked
			if ok {
				socket.token = hello.SessionID
			}
			h.mu.Unlock()
			if !ok {
				return
			}
			token = hello.SessionID
			if err = artSocketWrite(conn, 1, []byte(`{"ready":true}`)); err != nil {
				return
			}
		} else {
			var cmd MutatingCommand
			if json.Unmarshal(raw, &cmd) != nil || cmd.SessionID != token {
				return
			}
			var ack CommandAck
			h.runSync(ctx, func() { ack = h.ExecuteCommand(cmd) })
			response, err := json.Marshal(ack)
			if err != nil || ctx.Err() != nil || artSocketWrite(conn, 1, response) != nil {
				return
			}
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	}
}

func artSocketWrite(conn net.Conn, opcode byte, payload []byte) error {
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	header := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(n))
	case n <= 65535:
		header = binary.BigEndian.AppendUint16(append(header, 126), uint16(n))
	default:
		header = binary.BigEndian.AppendUint64(append(header, 127), uint64(n))
	}
	buf := net.Buffers{header, payload}
	_, err := buf.WriteTo(conn)
	return err
}

func artSocketMessage(reader *bufio.ReadWriter, conn net.Conn) ([]byte, error) {
	var message bytes.Buffer
	var fragmented bool
	for {
		var head [2]byte
		if _, err := io.ReadFull(reader, head[:]); err != nil {
			return nil, err
		}
		final, op := head[0]&128 != 0, head[0]&15
		if head[0]&112 != 0 || head[1]&128 == 0 {
			return nil, errors.New("invalid masked frame")
		}
		length := uint64(head[1] & 127)
		if length == 126 {
			var v uint16
			if err := binary.Read(reader, binary.BigEndian, &v); err != nil {
				return nil, err
			}
			length = uint64(v)
			if length < 126 {
				return nil, errors.New("invalid frame length")
			}
		} else if length == 127 {
			if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
				return nil, err
			}
			if length <= 65535 {
				return nil, errors.New("invalid frame length")
			}
		}
		control := op >= 8
		if control && (!final || length > 125) || length > MaxPayloadBytes || !control && length > uint64(MaxPayloadBytes-message.Len()) {
			return nil, errors.New("frame exceeds limit")
		}
		var mask [4]byte
		if _, err := io.ReadFull(reader, mask[:]); err != nil {
			return nil, err
		}
		data := make([]byte, int(length))
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		for i := range data {
			data[i] ^= mask[i%4]
		}
		switch op {
		case 8:
			_ = artSocketWrite(conn, 8, nil)
			return nil, io.EOF
		case 9:
			if err := artSocketWrite(conn, 10, data); err != nil {
				return nil, err
			}
			continue
		case 10:
			continue
		case 0:
			if !fragmented {
				return nil, errors.New("unexpected continuation")
			}
		case 1:
			if fragmented {
				return nil, errors.New("unfinished text message")
			}
		default:
			return nil, errors.New("unsupported opcode")
		}
		message.Write(data)
		if final {
			if !utf8.Valid(message.Bytes()) {
				return nil, errors.New("invalid text")
			}
			return message.Bytes(), nil
		}
		fragmented = true
	}
}
