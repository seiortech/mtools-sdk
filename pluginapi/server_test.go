package pluginapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestServeCancellationAndEOF(t *testing.T) {
	host, child := net.Pipe()
	defer host.Close()
	host.SetDeadline(time.Now().Add(5 * time.Second))
	identity := InitializeResult{Protocol: Protocol, PluginID: "org.example.echo", Version: "1.0.0"}
	finished := make(chan error, 1)
	go func() {
		finished <- Serve(t.Context(), child, child, identity, RunnerFunc(func(ctx context.Context, p RunParams, emit func(Progress) error) (RunResult, error) {
			if err := emit(Progress{JobID: p.JobID, Message: "ready"}); err != nil {
				return RunResult{}, err
			}
			<-ctx.Done()
			return RunResult{}, ctx.Err()
		}))
	}()
	send := func(id uint64, method string, p any) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(host, Message{JSONRPC: "2.0", ID: id, Method: method, Params: raw}); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(host)
	send(1, MethodInitialize, identity)
	if m, err := ReadMessage(reader); err != nil || m.ID != 1 {
		t.Fatalf("initialize: %v %v", m, err)
	}
	send(2, MethodRun, RunParams{JobID: "run-test", Tool: "echo", Action: "hold", Inputs: map[string][]string{}, Settings: map[string]string{}})
	if m, err := ReadMessage(reader); err != nil || m.Method != MethodProgress {
		t.Fatalf("progress: %v %v", m, err)
	}
	send(0, MethodCancel, CancelParams{JobID: "run-test"})
	if m, err := ReadMessage(reader); err != nil || m.ID != 2 || m.Error == nil || m.Error.Code != -32800 {
		t.Fatalf("cancel response: %v %v", m, err)
	}
	// Late post-completion MethodCancel must be ignored without closing Serve.
	send(0, MethodCancel, CancelParams{JobID: "run-test"})
	host.Close()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop at EOF")
	}
}

func TestServeNilAndProtocolRegressions(t *testing.T) {
	id := InitializeResult{Protocol: Protocol, PluginID: "org.example.echo", Version: "1.0.0"}
	if err := Serve(nil, nil, nil, id, nil); err == nil {
		t.Fatal("expected Serve with nil args to return error")
	}
	if err := ServeLive(nil, nil, nil, id, nil, nil); err == nil {
		t.Fatal("expected ServeLive with nil args to return error")
	}
	var nilSess *UISession
	if err := nilSess.Render(UITree{Rev: 1, Root: UINode{ID: "r", Kind: UINodeColumn}}); err == nil {
		t.Fatal("expected nil UISession.Render to return error")
	}
	if nilSess.AssetsDir() != "" || nilSess.SharedToolsDir() != "" {
		t.Fatal("expected empty strings from nil UISession getters")
	}
}

type panicServeRunner struct{}

func (panicServeRunner) Run(_ context.Context, _ RunParams, _ func(Progress) error) (RunResult, error) {
	panic("boom in Serve Run")
}

func (panicServeRunner) Inspect(_ context.Context, _ InspectParams) (InspectResult, error) {
	panic("boom in Serve Inspect")
}

func TestServePanicRecovery(t *testing.T) {
	host, child := net.Pipe()
	defer host.Close()
	host.SetDeadline(time.Now().Add(5 * time.Second))

	identity := InitializeResult{Protocol: Protocol, PluginID: "org.example.echo", Version: "1.0.0"}
	finished := make(chan error, 1)
	go func() {
		finished <- Serve(t.Context(), child, child, identity, panicServeRunner{})
	}()

	send := func(id uint64, method string, p any) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteMessage(host, Message{JSONRPC: "2.0", ID: id, Method: method, Params: raw}); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(host)

	send(1, MethodInitialize, identity)
	if m, err := ReadMessage(reader); err != nil || m.ID != 1 || m.Error != nil {
		t.Fatalf("initialize: %+v err=%v", m, err)
	}

	send(2, MethodRun, RunParams{JobID: "run-panic", Tool: "echo", Action: "boom", Inputs: map[string][]string{}, Settings: map[string]string{}})
	mRun, err := ReadMessage(reader)
	if err != nil {
		t.Fatalf("read run reply: %v", err)
	}
	if mRun.ID != 2 || mRun.Error == nil || mRun.Error.Code != -32000 {
		t.Fatalf("expected -32000 for panicked Run in Serve, got %+v", mRun)
	}

	send(3, MethodInspect, InspectParams{Tool: "echo", Inputs: map[string][]string{}, Settings: map[string]string{}})
	mInspect, err := ReadMessage(reader)
	if err != nil {
		t.Fatalf("read inspect reply: %v", err)
	}
	if mInspect.ID != 3 || mInspect.Error == nil || mInspect.Error.Code != -32000 {
		t.Fatalf("expected -32000 for panicked Inspect in Serve, got %+v", mInspect)
	}

	_ = host.Close()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Serve exited with error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop at EOF")
	}
}
