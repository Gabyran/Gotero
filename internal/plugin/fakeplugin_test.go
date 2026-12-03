package plugin

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
	"time"
)

const fakePluginArg = "--gotero-fake-plugin"

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == fakePluginArg {
		fakePluginServe()
		return
	}
	os.Exit(m.Run())
}

func fakePluginServe() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for in.Scan() {
		var msg struct {
			Method string `json:"method"`
			ID     *int64 `json:"id"`
			Params struct {
				Command string `json:"command"`
			} `json:"params"`
		}
		if err := json.Unmarshal(in.Bytes(), &msg); err != nil {
			continue
		}
		if msg.Params.Command == "crash" {
			os.Exit(1)
		}
		if msg.Params.Command == "slow" {
			time.Sleep(30 * time.Second)
		}
		if msg.ID == nil {
			continue
		}
		var res any
		if msg.Method == "initialize" {
			res = map[string]any{"name": "fake", "protocol": 1}
		} else {
			res = map[string]any{"text": "cited:" + msg.Params.Command}
		}
		line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *msg.ID, "result": res})
		if err != nil {
			continue
		}
		os.Stdout.Write(append(line, '\n'))
	}
}
