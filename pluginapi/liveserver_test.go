package pluginapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestServeLiveLifecycle(t *testing.T) {
	inRead, inWrite := io.Pipe()
	outRead, outWrite := io.Pipe()

	id := InitializeResult{Protocol: Protocol, PluginID: "org.example.live", Version: "1.0.0"}
	var sharedToolsDir string
	live := &stubLiveApp{
		onOpen: func(ctx context.Context, p UIOpenParams, s *UISession) (UITree, error) {
			sharedToolsDir = s.SharedToolsDir()
			return UITree{
				Root: UINode{
					ID:   "root",
					Kind: UINodeColumn,
					Children: []UINode{
						{ID: "msg", Kind: UINodeText, Props: map[string]json.RawMessage{"text": json.RawMessage(`"ready"`)}},
					},
				},
			}, nil
		},
		onEvent: func(ctx context.Context, ev UIEvent, s *UISession) error {
			return s.Render(UITree{
				Root: UINode{
					ID:   "root",
					Kind: UINodeColumn,
					Children: []UINode{
						{ID: "msg", Kind: UINodeText, Props: map[string]json.RawMessage{"text": json.RawMessage(`"updated"`)}},
					},
				},
			})
		},
	}
	done := make(chan error, 1)
	go func() {
		done <- ServeLive(context.Background(), inRead, outWrite, id, nil, live)
	}()

	send := func(m Message) {
		t.Helper()
		if err := WriteMessage(inWrite, m); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(outRead)
	recv := func() Message {
		t.Helper()
		m, err := ReadMessage(reader)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	initParams, _ := json.Marshal(id)
	send(Message{JSONRPC: "2.0", ID: 1, Method: MethodInitialize, Params: initParams})
	r1 := recv()
	if r1.ID != 1 || r1.Error != nil {
		t.Fatalf("unexpected init reply: %+v", r1)
	}

	wantSharedDir := filepath.Join(t.TempDir(), "mtools-shared-tools")
	openParams, _ := json.Marshal(UIOpenParams{
		Tool:     "echo",
		Viewport: UIViewport{Width: 800, Height: 600},
		Settings: map[string]string{SettingSharedToolsDir: wantSharedDir},
	})
	send(Message{JSONRPC: "2.0", ID: 2, Method: MethodUIOpen, Params: openParams})
	r2 := recv()
	if r2.ID != 2 || r2.Error != nil {
		t.Fatalf("unexpected open reply: %+v", r2)
	}
	if sharedToolsDir != wantSharedDir {
		t.Fatalf("expected session.SharedToolsDir() == %q, got %q", wantSharedDir, sharedToolsDir)
	}
	tree, err := DecodeTree(r2.Result)
	if err != nil || tree.Rev != 1 {
		t.Fatalf("invalid open tree: %+v err=%v", tree, err)
	}

	evParams, _ := json.Marshal(UIEvent{Rev: 1, Node: "btn", Kind: UIEventClick})
	send(Message{JSONRPC: "2.0", Method: MethodUIEvent, Params: evParams})
	n := recv()
	if n.Method != MethodUITree {
		t.Fatalf("expected ui.tree notification, got %+v", n)
	}
	tree2, err := DecodeTree(n.Params)
	if err != nil || tree2.Rev != 2 {
		t.Fatalf("invalid pushed tree: %+v err=%v", tree2, err)
	}

	closeParams, _ := json.Marshal(UICloseParams{Tool: "echo"})
	send(Message{JSONRPC: "2.0", Method: MethodUIClose, Params: closeParams})
	if err := <-done; err != nil {
		t.Fatalf("ServeLive exited with error: %v", err)
	}
}

func TestUISessionRenderConcurrentOrder(t *testing.T) {
	var mu sync.Mutex
	var revs []uint64
	s := &UISession{
		opened: true,
		write: func(m Message) error {
			tree, err := DecodeTree(m.Params)
			if err != nil {
				return err
			}
			mu.Lock()
			revs = append(revs, tree.Rev)
			mu.Unlock()
			return nil
		},
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Render(UITree{
				Root: UINode{ID: "root", Kind: UINodeColumn},
			})
			if err != nil {
				t.Errorf("Render failed: %v", err)
			}
		}()
	}
	wg.Wait()

	if len(revs) != 16 {
		t.Fatalf("expected 16 rendered trees, got %d", len(revs))
	}
	for i := 1; i < len(revs); i++ {
		if revs[i] <= revs[i-1] {
			t.Fatalf("out-of-order revisions on wire: %v", revs)
		}
	}
}

type panicInspectRunner struct{}

func (panicInspectRunner) Run(ctx context.Context, p RunParams, emit func(Progress) error) (RunResult, error) {
	return RunResult{JobID: p.JobID, Outputs: []string{}, Summary: "ok"}, nil
}

func (panicInspectRunner) Inspect(ctx context.Context, p InspectParams) (InspectResult, error) {
	panic("boom inspect")
}

func TestServeLiveOpenRenderRaceAndPanicRecovery(t *testing.T) {
	inRead, inWrite := io.Pipe()
	outRead, outWrite := io.Pipe()

	id := InitializeResult{Protocol: Protocol, PluginID: "org.example.live", Version: "1.0.0"}
	var preOpenErr error
	openStarted := make(chan struct{})
	renderDone := make(chan struct{})
	stopStress := make(chan struct{})
	live := &stubLiveApp{
		onOpen: func(ctx context.Context, p UIOpenParams, s *UISession) (UITree, error) {
			close(openStarted)
			// Concurrent Render before Open returns must be rejected with ErrProtocol
			// and never race ahead of ui.open's reply on the wire.
			preOpenErr = s.Render(UITree{Root: UINode{ID: "early", Kind: UINodeColumn}})
			go func() {
				// Actively stress Render across the Open return / openAndReply boundary.
				for {
					select {
					case <-ctx.Done():
						return
					case <-stopStress:
						return
					default:
					}
					_ = s.Render(UITree{Root: UINode{ID: "race", Kind: UINodeColumn}})
				}
			}()
			<-renderDone
			return UITree{Root: UINode{ID: "root", Kind: UINodeColumn}}, nil
		},
		onEvent: func(ctx context.Context, ev UIEvent, s *UISession) error {
			if ev.Kind == UIEventClick {
				panic("boom event")
			}
			return nil
		},
	}
	done := make(chan error, 1)
	go func() {
		done <- ServeLive(context.Background(), inRead, outWrite, id, panicInspectRunner{}, live)
	}()

	send := func(m Message) {
		t.Helper()
		if err := WriteMessage(inWrite, m); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(outRead)
	recv := func() Message {
		t.Helper()
		m, err := ReadMessage(reader)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	initParams, _ := json.Marshal(id)
	send(Message{JSONRPC: "2.0", ID: 1, Method: MethodInitialize, Params: initParams})
	if r1 := recv(); r1.ID != 1 || r1.Error != nil {
		t.Fatalf("unexpected init reply: %+v", r1)
	}

	openParams, _ := json.Marshal(UIOpenParams{Tool: "echo", Viewport: UIViewport{Width: 800, Height: 600}})
	send(Message{JSONRPC: "2.0", ID: 2, Method: MethodUIOpen, Params: openParams})
	<-openStarted
	close(renderDone)

	r2 := recv()
	if r2.ID != 2 || r2.Error != nil {
		t.Fatalf("expected ui.open reply ID=2 first, got %+v", r2)
	}
	if preOpenErr != ErrProtocol {
		t.Fatalf("expected pre-open Render to return ErrProtocol, got %v", preOpenErr)
	}
	// Drain any post-open ui.tree pushed by the stress goroutine before sending Inspect.
	var r3 Message
	inpSent := false
	for {
		if !inpSent {
			inspParams, _ := json.Marshal(InspectParams{Tool: "echo", Inputs: map[string][]string{}, Settings: map[string]string{}})
			send(Message{JSONRPC: "2.0", ID: 3, Method: MethodInspect, Params: inspParams})
			inpSent = true
		}
		m := recv()
		if m.Method == MethodUITree {
			continue
		}
		r3 = m
		break
	}
	if r3.ID != 3 || r3.Error == nil || r3.Error.Code != -32000 {
		t.Fatalf("expected recovered inspect error -32000, got %+v", r3)
	}

	// Run + post-completion MethodCancel must not kill ServeLive.
	close(stopStress)
	runParams, _ := json.Marshal(RunParams{JobID: "job-1", Tool: "echo", Action: "run", Inputs: map[string][]string{}, Settings: map[string]string{}})
	send(Message{JSONRPC: "2.0", ID: 4, Method: MethodRun, Params: runParams})
	var r4 Message
	for {
		m := recv()
		if m.Method == MethodUITree {
			continue
		}
		r4 = m
		break
	}
	if r4.ID != 4 || r4.Error != nil {
		t.Fatalf("unexpected run reply: %+v", r4)
	}
	cancelParams, _ := json.Marshal(CancelParams{JobID: "job-1"})
	send(Message{JSONRPC: "2.0", Method: MethodCancel, Params: cancelParams})

	// Panicking Event must be recovered cleanly.
	evParams, _ := json.Marshal(UIEvent{Rev: 1, Node: "btn", Kind: UIEventClick})
	send(Message{JSONRPC: "2.0", Method: MethodUIEvent, Params: evParams})
	if err := <-done; err == nil {
		t.Fatal("expected ServeLive to exit with error on panicked Event")
	}
}

func TestServeLiveCloserAndNonFatalEvent(t *testing.T) {
	host, child := net.Pipe()
	defer host.Close()
	host.SetDeadline(time.Now().Add(5 * time.Second))

	id := InitializeResult{Protocol: Protocol, PluginID: "org.example.live", Version: "1.0.0"}
	live := &stubLiveApp{
		onEvent: func(_ context.Context, ev UIEvent, _ *UISession) error {
			if ev.Kind == UIEventClick {
				return errors.New("non-fatal ordinary event error")
			}
			return nil
		},
	}
	done := make(chan error, 1)
	go func() {
		done <- ServeLive(t.Context(), child, child, id, nil, live)
	}()

	send := func(m Message) {
		t.Helper()
		if err := WriteMessage(host, m); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(host)

	initRaw, _ := json.Marshal(id)
	send(Message{JSONRPC: "2.0", ID: 1, Method: MethodInitialize, Params: initRaw})
	if _, err := ReadMessage(reader); err != nil {
		t.Fatal(err)
	}

	// MethodRun with nil runner returns -32601
	runRaw, _ := json.Marshal(RunParams{JobID: "j1", Tool: "live", Action: "a", Inputs: map[string][]string{}, Settings: map[string]string{}})
	send(Message{JSONRPC: "2.0", ID: 2, Method: MethodRun, Params: runRaw})
	if r, err := ReadMessage(reader); err != nil || r.Error == nil || r.Error.Code != -32601 {
		t.Fatalf("expected -32601 for MethodRun with nil runner, got %+v err=%v", r, err)
	}

	openRaw, _ := json.Marshal(UIOpenParams{Tool: "live", Viewport: UIViewport{Width: 800, Height: 600}})
	send(Message{JSONRPC: "2.0", ID: 3, Method: MethodUIOpen, Params: openRaw})
	if r, err := ReadMessage(reader); err != nil || r.Error != nil {
		t.Fatalf("ui.open failed: %+v err=%v", r, err)
	}

	// Ordinary Event error is non-fatal
	evRaw, _ := json.Marshal(UIEvent{Rev: 1, Node: "btn", Kind: UIEventClick})
	send(Message{JSONRPC: "2.0", Method: MethodUIEvent, Params: evRaw})

	// Clean ui.close invokes LiveUICloser.Close once
	closeRaw, _ := json.Marshal(UICloseParams{Tool: "live"})
	send(Message{JSONRPC: "2.0", Method: MethodUIClose, Params: closeRaw})
	if err := <-done; err != nil {
		t.Fatalf("expected clean exit on ui.close, got %v", err)
	}
	if live.closeCalls != 1 {
		t.Fatalf("expected Close() called once, got %d", live.closeCalls)
	}
}

type panicRunRunner struct{}

func (panicRunRunner) Run(_ context.Context, _ RunParams, _ func(Progress) error) (RunResult, error) {
	panic("boom in run")
}

func TestServeLivePanicRecovery(t *testing.T) {
	t.Run("Open and Run panics return -32000", func(t *testing.T) {
		host, child := net.Pipe()
		defer host.Close()
		host.SetDeadline(time.Now().Add(5 * time.Second))

		id := InitializeResult{Protocol: Protocol, PluginID: "org.example.live", Version: "1.0.0"}
		live := &stubLiveApp{
			onOpen: func(_ context.Context, _ UIOpenParams, _ *UISession) (UITree, error) {
				panic("boom in open")
			},
		}
		done := make(chan error, 1)
		go func() {
			done <- ServeLive(t.Context(), child, child, id, panicRunRunner{}, live)
		}()

		send := func(m Message) {
			t.Helper()
			if err := WriteMessage(host, m); err != nil {
				t.Fatal(err)
			}
		}
		reader := bufio.NewReader(host)

		initRaw, _ := json.Marshal(id)
		send(Message{JSONRPC: "2.0", ID: 1, Method: MethodInitialize, Params: initRaw})
		if r, err := ReadMessage(reader); err != nil || r.Error != nil {
			t.Fatalf("init failed: %+v err=%v", r, err)
		}

		openRaw, _ := json.Marshal(UIOpenParams{Tool: "live", Viewport: UIViewport{Width: 800, Height: 600}})
		send(Message{JSONRPC: "2.0", ID: 2, Method: MethodUIOpen, Params: openRaw})
		rOpen, err := ReadMessage(reader)
		if err != nil {
			t.Fatalf("read open reply: %v", err)
		}
		if rOpen.Error == nil || rOpen.Error.Code != -32000 {
			t.Fatalf("expected -32000 for panicked Open, got %+v", rOpen.Error)
		}

		runRaw, _ := json.Marshal(RunParams{JobID: "j1", Tool: "live", Action: "a", Inputs: map[string][]string{}, Settings: map[string]string{}})
		send(Message{JSONRPC: "2.0", ID: 3, Method: MethodRun, Params: runRaw})
		rRun, err := ReadMessage(reader)
		if err != nil {
			t.Fatalf("read run reply: %v", err)
		}
		if rRun.Error == nil || rRun.Error.Code != -32000 {
			t.Fatalf("expected -32000 for panicked Run, got %+v", rRun.Error)
		}

		_ = host.Close()
		<-done
	})

	t.Run("Close panic recovered cleanly on ui.close", func(t *testing.T) {
		host, child := net.Pipe()
		defer host.Close()
		host.SetDeadline(time.Now().Add(5 * time.Second))

		id := InitializeResult{Protocol: Protocol, PluginID: "org.example.live", Version: "1.0.0"}
		live := &stubLiveApp{
			onClose: func(_ context.Context) error {
				panic("boom in close")
			},
		}
		done := make(chan error, 1)
		go func() {
			done <- ServeLive(t.Context(), child, child, id, nil, live)
		}()

		send := func(m Message) {
			t.Helper()
			if err := WriteMessage(host, m); err != nil {
				t.Fatal(err)
			}
		}
		reader := bufio.NewReader(host)

		initRaw, _ := json.Marshal(id)
		send(Message{JSONRPC: "2.0", ID: 1, Method: MethodInitialize, Params: initRaw})
		if _, err := ReadMessage(reader); err != nil {
			t.Fatal(err)
		}

		openRaw, _ := json.Marshal(UIOpenParams{Tool: "live", Viewport: UIViewport{Width: 800, Height: 600}})
		send(Message{JSONRPC: "2.0", ID: 2, Method: MethodUIOpen, Params: openRaw})
		if r, err := ReadMessage(reader); err != nil || r.Error != nil {
			t.Fatalf("ui.open failed: %+v err=%v", r, err)
		}

		closeRaw, _ := json.Marshal(UICloseParams{Tool: "live"})
		send(Message{JSONRPC: "2.0", Method: MethodUIClose, Params: closeRaw})
		if err := <-done; err != nil {
			t.Fatalf("expected clean exit on panicked Close during ui.close, got %v", err)
		}
	})
}
