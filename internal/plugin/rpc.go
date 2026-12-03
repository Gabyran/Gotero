package plugin

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	mu     sync.Mutex
	nextID int64
	wait   map[int64]chan response
	wmu    sync.Mutex
	dead   bool
	err    error
}

func startProc(argv []string, dir string) (*proc, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, stdin: stdin, wait: map[int64]chan response{}}
	go p.read(stdout)
	go func() {
		s := bufio.NewScanner(stderr)
		for s.Scan() {
		}
	}()
	return p, nil
}

func (p *proc) read(r io.Reader) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for s.Scan() {
		line := s.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg response
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if msg.ID == nil {
			continue
		}
		p.mu.Lock()
		ch, ok := p.wait[*msg.ID]
		delete(p.wait, *msg.ID)
		p.mu.Unlock()
		if ok {
			ch <- msg
		}
	}
	p.mu.Lock()
	p.dead = true
	p.err = errors.New("plugin exited")
	for id, ch := range p.wait {
		delete(p.wait, id)
		close(ch)
	}
	p.mu.Unlock()
}

func (p *proc) send(msg map[string]any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_, err = p.stdin.Write(data)
	return err
}

func (p *proc) Call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	p.mu.Lock()
	if p.dead {
		p.mu.Unlock()
		return nil, errors.New("plugin not running")
	}
	p.nextID++
	id := p.nextID
	ch := make(chan response, 1)
	p.wait[id] = ch
	p.mu.Unlock()

	msg := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	if err := p.send(msg); err != nil {
		return nil, err
	}
	select {
	case res, ok := <-ch:
		if !ok {
			return nil, errors.New("plugin crashed")
		}
		if res.Error != nil {
			return nil, fmt.Errorf("%s", res.Error.Message)
		}
		return res.Result, nil
	case <-time.After(timeout):
		p.mu.Lock()
		delete(p.wait, id)
		p.mu.Unlock()
		p.Kill()
		return nil, fmt.Errorf("timeout after %s", timeout)
	}
}

func (p *proc) Notify(method string, params any) {
	p.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (p *proc) Kill() {
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
}

func (p *proc) Close() {
	p.Kill()
	p.stdin.Close()
	p.cmd.Wait()
}
