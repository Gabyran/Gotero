package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"gotero/internal/ops"
)

const (
	stdioReadBufSize  = 64 * 1024
	maxStdioLineBytes = 32 << 20
)

var errStdioLineTooLong = errors.New("mcpserver: stdio JSON-RPC line exceeds maximum length")

type stdioLine struct {
	data []byte
	err  error
}

// ServeStdio serves newline-delimited JSON-RPC 2.0 MCP messages from r to w until io.EOF or ctx.Done().
func ServeStdio(ctx context.Context, r io.Reader, w io.Writer, reg *ops.Registry, exec OpsExecutor, policy AccessPolicy) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return errors.New("mcpserver: nil stdio reader")
	}
	if w == nil {
		return errors.New("mcpserver: nil stdio writer")
	}
	if ctx.Err() != nil {
		return nil
	}

	disp := newOpsDispatcher(reg, exec, policy)
	lineCh := make(chan stdioLine)
	stopCh := make(chan struct{})
	defer close(stopCh)

	go func() {
		defer close(lineCh)
		br := bufio.NewReaderSize(r, stdioReadBufSize)
		for {
			line, err := readStdioLine(br, maxStdioLineBytes)
			if len(line) > 0 || err != nil {
				select {
				case lineCh <- stdioLine{data: line, err: err}:
				case <-stopCh:
					return
				}
			}
			if err != nil && !errors.Is(err, errStdioLineTooLong) {
				return
			}
		}
	}()

	for {
		if ctx.Err() != nil {
			return nil
		}
		var msg stdioLine
		var ok bool
		select {
		case <-ctx.Done():
			return nil
		case msg, ok = <-lineCh:
			if !ok {
				return nil
			}
		}

		if len(msg.data) > 0 {
			trimmed := bytes.TrimSpace(msg.data)
			if len(trimmed) > 0 {
				payload, hasReply := dispatchJSONRPC(ctx, trimmed, disp.call)
				if ctx.Err() != nil {
					return nil
				}
				if hasReply {
					if err := writeStdioLine(w, payload); err != nil {
						if ctx.Err() != nil {
							return nil
						}
						return err
					}
				}
			}
		}

		if msg.err != nil {
			if errors.Is(msg.err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			if errors.Is(msg.err, errStdioLineTooLong) {
				if err := writeStdioLine(w, parseError()); err != nil {
					if ctx.Err() != nil {
						return nil
					}
					return err
				}
				continue
			}
			return msg.err
		}
	}
}

func writeStdioLine(w io.Writer, v any) error {
	out, err := json.Marshal(v)
	if err != nil {
		return err
	}
	out = append(out, '\n')
	_, err = w.Write(out)
	return err
}

func readStdioLine(br *bufio.Reader, maxBytes int) ([]byte, error) {
	frag, err := br.ReadSlice('\n')
	if err == nil {
		if len(frag) > maxBytes {
			return nil, errStdioLineTooLong
		}
		out := make([]byte, len(frag))
		copy(out, frag)
		return out, nil
	}
	if errors.Is(err, io.EOF) {
		if len(frag) == 0 {
			return nil, io.EOF
		}
		if len(frag) > maxBytes {
			return nil, errStdioLineTooLong
		}
		out := make([]byte, len(frag))
		copy(out, frag)
		return out, io.EOF
	}
	if !errors.Is(err, bufio.ErrBufferFull) {
		return nil, err
	}

	buf := make([]byte, 0, len(frag)*2)
	buf = append(buf, frag...)
	tooLong := len(buf) > maxBytes
	for {
		frag, err = br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(frag) > maxBytes {
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, frag...)
			}
		}
		if err == nil {
			if tooLong {
				return nil, errStdioLineTooLong
			}
			return buf, nil
		}
		if errors.Is(err, io.EOF) {
			if tooLong {
				return nil, errStdioLineTooLong
			}
			return buf, io.EOF
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}
