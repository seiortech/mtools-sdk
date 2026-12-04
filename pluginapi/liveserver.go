package pluginapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
)

// LiveUI is implemented by sidecars that drive a dynamic native UI tree while
// their workspace is open. Open and Event are called sequentially by ServeLive.
type LiveUI interface {
	Open(ctx context.Context, params UIOpenParams, session *UISession) (UITree, error)
	Event(ctx context.Context, event UIEvent, session *UISession) error
}

// LiveUICloser is an optional interface a LiveUI implementation may implement
// to release resources when the session closes. Close is invoked at most once.
type LiveUICloser interface {
	Close(ctx context.Context) error
}

var errLiveEventPanic = errors.New("live UI event panicked")

// UISession lets a LiveUI plugin push updated UI trees, locate its private
// asset directory ($MTOOLS_UI_ASSETS), and access the host's shared tools
// directory and cross-plugin binary resolver.
type UISession struct {
	metaMu      sync.Mutex
	renderMu    sync.Mutex
	opened      bool
	rev         uint64
	write       func(Message) error
	assets      string
	sharedTools SharedToolsProvider
	logger      *slog.Logger
	levelVar    *slog.LevelVar
}

// Logger returns the structured stderr logger for this Live UI session.
func (s *UISession) Logger() *slog.Logger {
	if s == nil {
		return DefaultLogger()
	}
	s.metaMu.Lock()
	l := s.logger
	s.metaMu.Unlock()
	if l == nil {
		return DefaultLogger()
	}
	return l
}

// SetLogLevel updates the session's dynamic log level when backed by ServeLive's
// default stderr logger.
func (s *UISession) SetLogLevel(level string) {
	if s == nil {
		return
	}
	s.metaMu.Lock()
	lv := s.levelVar
	s.metaMu.Unlock()
	if lv != nil {
		lv.Set(ParseLogLevel(level))
	}
}

func (s *UISession) setLogger(l *slog.Logger) {
	if s == nil || l == nil {
		return
	}
	s.metaMu.Lock()
	s.logger = l
	s.metaMu.Unlock()
}

// AssetsDir returns the host-provided private directory for image assets
// referenced as "asset:<name>".
func (s *UISession) AssetsDir() string {
	if s == nil {
		return ""
	}
	return s.assets
}

// SharedTools returns the SharedToolsProvider for this session, backed by the
// host-forwarded settings from ui.open and $MTOOLS_SHARED_TOOLS_DIR.
func (s *UISession) SharedTools() SharedToolsProvider {
	if s == nil {
		return NewSharedTools(nil)
	}
	s.metaMu.Lock()
	st := s.sharedTools
	s.metaMu.Unlock()
	if st == nil {
		return NewSharedTools(nil)
	}
	return st
}

// SharedToolsDir returns the effective default shared tools directory
// configured by the user in App Settings (default: <PathUserData>/tools).
func (s *UISession) SharedToolsDir() string {
	if s == nil {
		return ""
	}
	return s.SharedTools().SharedToolsDir()
}

func (s *UISession) setSharedTools(st SharedToolsProvider) {
	if s == nil {
		return
	}
	s.metaMu.Lock()
	s.sharedTools = st
	s.metaMu.Unlock()
}

// Render validates and pushes a full replacement UITree to the host. If
// tree.Rev is 0, Render assigns the next monotonic revision; otherwise tree.Rev
// must be strictly greater than any previously sent revision.
func (s *UISession) Render(tree UITree) error {
	if s == nil || s.write == nil {
		return ErrProtocol
	}
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	if !s.opened {
		return ErrProtocol
	}
	if tree.Rev == 0 {
		tree.Rev = s.rev + 1
	} else if tree.Rev <= s.rev {
		return ErrUITree
	}
	if err := tree.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		return ErrUITree
	}
	if err := s.write(Message{JSONRPC: "2.0", Method: MethodUITree, Params: raw}); err != nil {
		return err
	}
	s.rev = tree.Rev
	return nil
}

func (s *UISession) openAndReply(id uint64, tree UITree, reply func(uint64, any, *RPCError) error) (UITree, error) {
	if s == nil || reply == nil {
		return UITree{}, ErrProtocol
	}
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	if s.opened {
		return UITree{}, ErrProtocol
	}
	if tree.Rev == 0 {
		tree.Rev = s.rev + 1
	} else if tree.Rev <= s.rev {
		return UITree{}, ErrUITree
	}
	if err := tree.Validate(); err != nil {
		return UITree{}, err
	}
	if err := reply(id, tree, nil); err != nil {
		return UITree{}, err
	}
	s.rev = tree.Rev
	s.opened = true
	return tree, nil
}

// ServeLive runs a jsonrpc-stdio-v1 sidecar that supports both standard
// action execution (Runner / Inspector) and Live UI sessions (LiveUI).
func ServeLive(ctx context.Context, input io.ReadCloser, output io.Writer, identity InitializeResult, runner Runner, live LiveUI) error {
	if ctx == nil || input == nil || output == nil || identity.Validate() != nil || live == nil {
		return ErrProtocol
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	defer workers.Wait()
	defer func() { cancel(); input.Close() }()

	type incoming struct {
		m   Message
		err error
	}
	messages := make(chan incoming)
	workers.Go(func() {
		reader := bufio.NewReader(input)
		for {
			m, err := ReadMessage(reader)
			select {
			case messages <- incoming{m, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	})

	var writeMu sync.Mutex
	write := func(m Message) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return WriteMessage(output, m)
	}
	reply := func(id uint64, result any, failure *RPCError) error {
		m := Message{JSONRPC: "2.0", ID: id, Error: failure}
		if failure == nil {
			var err error
			m.Result, err = json.Marshal(result)
			if err != nil {
				return ErrProtocol
			}
		}
		return write(m)
	}

	var levelVar *slog.LevelVar
	baseLogger, hasExplicitLogger := loggerFromContextExplicit(ctx)
	if !hasExplicitLogger {
		levelVar = &slog.LevelVar{}
		levelVar.Set(EffectiveLogLevel())
		baseLogger = NewLogger(os.Stderr, &LogHandlerOptions{Level: levelVar})
	}

	session := &UISession{
		write:       write,
		assets:      os.Getenv("MTOOLS_UI_ASSETS"),
		sharedTools: NewSharedTools(nil),
		logger:      baseLogger,
		levelVar:    levelVar,
	}

	type completion struct {
		id     uint64
		result RunResult
		err    error
	}
	type inspectCompletion struct {
		id     uint64
		result InspectResult
		err    error
	}
	completed := make(chan completion, 1)
	inspectDone := make(chan inspectCompletion, 4)
	initialized := false
	uiOpened := false
	var closeOnce sync.Once
	closeLive := func() {
		if !uiOpened {
			return
		}
		closer, ok := live.(LiveUICloser)
		if !ok {
			return
		}
		closeOnce.Do(func() {
			callLiveClose(WithLogger(ctx, session.Logger()), closer, session)
		})
	}
	defer closeLive()
	var activeID string
	var activeCancel context.CancelFunc
	defer func() {
		if activeCancel != nil {
			activeCancel()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case done := <-completed:
			activeCancel()
			activeCancel, activeID = nil, ""
			var failure *RPCError
			if done.err != nil {
				failure = &RPCError{Code: -32000, Message: "Action failed"}
				if errors.Is(done.err, context.Canceled) {
					failure = &RPCError{Code: -32800, Message: "Action canceled"}
				}
			}
			if err := reply(done.id, done.result, failure); err != nil {
				return err
			}
		case done := <-inspectDone:
			var failure *RPCError
			if done.err != nil {
				failure = &RPCError{Code: -32000, Message: "Inspect failed"}
			}
			if err := reply(done.id, done.result, failure); err != nil {
				return err
			}
		case in := <-messages:
			if in.err != nil {
				if errors.Is(in.err, io.EOF) {
					return nil
				}
				return in.err
			}
			m := in.m
			if m.Method == "" {
				return ErrProtocol
			}
			switch m.Method {
			case MethodInitialize:
				var p InitializeParams
				if initialized || m.ID == 0 || DecodePayload(m.Params, &p) != nil ||
					p.Validate() != nil || p != identity {
					return ErrProtocol
				}
				if err := reply(m.ID, identity, nil); err != nil {
					return err
				}
				initialized = true
			case MethodUIOpen:
				var p UIOpenParams
				if !initialized || uiOpened || m.ID == 0 || DecodePayload(m.Params, &p) != nil || p.Validate() != nil {
					return ErrProtocol
				}
				session.setSharedTools(NewSharedTools(p.Settings))
				if p.Settings[SettingLogLevel] != "" {
					session.SetLogLevel(p.Settings[SettingLogLevel])
				}
				scopedLogger := baseLogger.With("tool", string(p.Tool))
				session.setLogger(scopedLogger)
				openCtx := WithLogger(ctx, scopedLogger)
				tree, err := callLiveOpen(openCtx, live, p, session, scopedLogger)
				if err != nil {
					scopedLogger.Error("live UI open failed", "err", RedactString(err.Error()))
					if err := reply(m.ID, nil, &RPCError{Code: -32000, Message: "UI open failed"}); err != nil {
						return err
					}
					continue
				}
				tree, err = session.openAndReply(m.ID, tree, reply)
				if err != nil {
					if errors.Is(err, ErrUITree) {
						scopedLogger.Error("live UI tree invalid", "err", RedactString(err.Error()))
						if rerr := reply(m.ID, nil, &RPCError{Code: -32000, Message: "UI open failed"}); rerr != nil {
							return rerr
						}
						continue
					}
					return err
				}
				scopedLogger.Debug("live UI opened", "rev", tree.Rev)
				uiOpened = true
			case MethodUIEvent:
				var ev UIEvent
				if !initialized || !uiOpened || m.ID != 0 || DecodePayload(m.Params, &ev) != nil || ev.Validate() != nil {
					return ErrProtocol
				}
				if err := callLiveEvent(WithLogger(ctx, session.Logger()), live, ev, session); err != nil {
					session.Logger().Error("live UI event failed", "node", ev.Node, "kind", ev.Kind, "err", RedactString(err.Error()))
					if isFatalLiveEventError(err) {
						return err
					}
				}
			case MethodUIClose:
				var p UICloseParams
				if !initialized || m.ID != 0 || DecodePayload(m.Params, &p) != nil || p.Validate() != nil {
					return ErrProtocol
				}
				closeLive()
				session.Logger().Debug("live UI closed")
				return nil
			case MethodInspect:
				if !initialized || m.ID == 0 {
					return ErrProtocol
				}
				inspector, ok := runner.(Inspector)
				if !ok {
					if err := reply(m.ID, nil, &RPCError{Code: -32601, Message: "Method not found"}); err != nil {
						return err
					}
					continue
				}
				var p InspectParams
				if DecodePayload(m.Params, &p) != nil || p.Validate() != nil {
					return ErrProtocol
				}
				if p.Settings[SettingLogLevel] != "" {
					session.SetLogLevel(p.Settings[SettingLogLevel])
				}
				inspLogger := baseLogger.With("tool", string(p.Tool))
				reqID := m.ID
				workers.Go(func() {
					defer func() {
						if r := recover(); r != nil {
							inspLogger.Error("plugin inspect panicked", "panic", RedactString(fmt.Sprint(r)))
							select {
							case inspectDone <- inspectCompletion{id: reqID, err: errors.New("inspect panicked")}:
							case <-ctx.Done():
							}
						}
					}()
					res, err := inspector.Inspect(WithLogger(ctx, inspLogger), p)
					if err == nil {
						err = res.Validate()
					}
					if err != nil {
						inspLogger.Error("inspect failed", "err", RedactString(err.Error()))
					}
					select {
					case inspectDone <- inspectCompletion{id: reqID, result: res, err: err}:
					case <-ctx.Done():
					}
				})
			case MethodRun:
				if !initialized || activeID != "" || m.ID == 0 {
					return ErrProtocol
				}
				if runner == nil {
					if err := reply(m.ID, nil, &RPCError{Code: -32601, Message: "Method not found"}); err != nil {
						return err
					}
					continue
				}
				var p RunParams
				if DecodePayload(m.Params, &p) != nil || p.Validate() != nil {
					return ErrProtocol
				}
				if p.Settings[SettingLogLevel] != "" {
					session.SetLogLevel(p.Settings[SettingLogLevel])
				}
				runLogger := baseLogger.With("tool", string(p.Tool), "job_id", p.JobID)
				actionCtx, actionCancel := context.WithCancel(WithLogger(ctx, runLogger))
				activeID, activeCancel = p.JobID, actionCancel
				workers.Go(func() {
					var actionDone bool
					defer func() {
						writeMu.Lock()
						actionDone = true
						writeMu.Unlock()
						if r := recover(); r != nil {
							runLogger.Error("plugin action panicked", "panic", RedactString(fmt.Sprint(r)))
							completed <- completion{m.ID, RunResult{}, errors.New("action panicked")}
						}
					}()
					runLogger.Debug("action started", "action", p.Action)
					emit := func(progress Progress) error {
						if err := progress.Validate(p.JobID); err != nil {
							return err
						}
						raw, err := json.Marshal(progress)
						if err != nil {
							return ErrProtocol
						}
						writeMu.Lock()
						defer writeMu.Unlock()
						if actionDone {
							return ErrProtocol
						}
						if err := actionCtx.Err(); err != nil {
							return err
						}
						return WriteMessage(output, Message{JSONRPC: "2.0", Method: MethodProgress, Params: raw})
					}
					result, err := runner.Run(actionCtx, p, emit)
					writeMu.Lock()
					actionDone = true
					writeMu.Unlock()
					if err == nil {
						err = actionCtx.Err()
					}
					if err == nil {
						err = result.Validate(p.JobID)
					}
					switch {
					case err == nil:
						runLogger.Debug("action completed", "action", p.Action, "outputs", len(result.Outputs))
					case errors.Is(err, context.Canceled):
						runLogger.Info("action canceled", "action", p.Action)
					default:
						runLogger.Error("action failed", "action", p.Action, "err", RedactString(err.Error()))
					}
					completed <- completion{m.ID, result, err}
				})
			case MethodCancel:
				var p CancelParams
				if !initialized || m.ID != 0 || DecodePayload(m.Params, &p) != nil || !ValidJobID(p.JobID) {
					return ErrProtocol
				}
				if activeID == "" {
					continue // ignore post-completion cancel race
				}
				if p.JobID != activeID {
					return ErrProtocol
				}
				activeCancel()
			default:
				if !initialized || m.ID == 0 {
					return ErrProtocol
				}
				if err := reply(m.ID, nil, &RPCError{Code: -32601, Message: "Method not found"}); err != nil {
					return err
				}
			}
		}
	}
}

func callLiveOpen(ctx context.Context, live LiveUI, p UIOpenParams, s *UISession, logger *slog.Logger) (tree UITree, err error) {
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error("live UI open panicked", "panic", RedactString(fmt.Sprint(r)))
			}
			err = errors.New("live UI open panicked")
		}
	}()
	return live.Open(ctx, p, s)
}

func callLiveEvent(ctx context.Context, live LiveUI, ev UIEvent, s *UISession) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.Logger().Error("live UI event panicked", "node", ev.Node, "kind", ev.Kind, "panic", RedactString(fmt.Sprint(r)))
			err = errLiveEventPanic
		}
	}()
	return live.Event(ctx, ev, s)
}

func isFatalLiveEventError(err error) bool {
	return errors.Is(err, errLiveEventPanic) ||
		errors.Is(err, ErrProtocol) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrClosedPipe) ||
		errors.Is(err, io.ErrShortWrite)
}

func callLiveClose(ctx context.Context, closer LiveUICloser, s *UISession) {
	defer func() {
		if r := recover(); r != nil {
			s.Logger().Error("live UI close panicked", "panic", RedactString(fmt.Sprint(r)))
		}
	}()
	if err := closer.Close(ctx); err != nil {
		s.Logger().Error("live UI close failed", "err", RedactString(err.Error()))
	}
}
