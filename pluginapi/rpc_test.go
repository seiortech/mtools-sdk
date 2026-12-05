package pluginapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

func TestRPCGoldenFrames(t *testing.T) {
	for _, frame := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocol":"jsonrpc-stdio-v1","plugin_id":"org.example.echo","version":"1.0.0"}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocol":"jsonrpc-stdio-v1","plugin_id":"org.example.echo","version":"1.0.0"}}`,
		`{"jsonrpc":"2.0","method":"cancel","params":{"job_id":"run-example"}}`,
		`{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"message":"Action failed"}}`,
	} {
		t.Run(frame, func(t *testing.T) {
			m, err := ReadMessage(bufio.NewReader(strings.NewReader(frame + "\n")))
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := WriteMessage(&out, m); err != nil || out.String() != frame+"\n" {
				t.Fatalf("golden mismatch: %s %v", out.String(), err)
			}
		})
	}
}

func TestRPCRejectsAmbiguousFrames(t *testing.T) {
	for name, frame := range map[string]string{
		"duplicate":     `{"jsonrpc":"2.0","id":1,"id":2,"result":{}}` + "\n",
		"nested":        `{"jsonrpc":"2.0","id":1,"result":{"x":1,"x":2}}` + "\n",
		"escaped":       `{"jsonrpc":"2.0","id":1,"\u0069d":2,"result":{}}` + "\n",
		"case":          `{"JSONRPC":"2.0","id":1,"result":{}}` + "\n",
		"unknown":       `{"jsonrpc":"2.0","id":1,"extra":1,"result":{}}` + "\n",
		"null":          `{"jsonrpc":"2.0","id":1,"result":null}` + "\n",
		"batch":         `[]` + "\n",
		"fractional id": `{"jsonrpc":"2.0","id":1.5,"result":{}}` + "\n",
		"string id":     `{"jsonrpc":"2.0","id":"1","result":{}}` + "\n",
		"zero id":       `{"jsonrpc":"2.0","id":0,"method":"progress","params":{}}` + "\n",
		"both":          `{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":-1,"message":"x"}}` + "\n",
		"method result": `{"jsonrpc":"2.0","id":1,"method":"run","params":{},"result":{}}` + "\n",
		"no delimiter":  `{"jsonrpc":"2.0","id":1,"result":{}}`,
		"empty":         "\n",
		"trailing":      `{"jsonrpc":"2.0","id":1,"result":{}} {}` + "\n",
		"large":         strings.Repeat(" ", MaxMessageBytes+1) + "\n",
		"utf8":          "\xff\n",
		"deep":          `{"jsonrpc":"2.0","id":1,"result":` + strings.Repeat("[", 90) + "0" + strings.Repeat("]", 90) + "}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadMessage(bufio.NewReader(strings.NewReader(frame))); !errors.Is(err, ErrProtocol) {
				t.Fatalf("accepted frame: %v", err)
			}
		})
	}
	if _, err := ReadMessage(bufio.NewReader(strings.NewReader(""))); !errors.Is(err, io.EOF) {
		t.Fatalf("empty stream: %v", err)
	}
}

func TestRPCPayloadBounds(t *testing.T) {
	valid := RunParams{JobID: "run-one", Tool: "echo", Action: "echo", Inputs: map[string][]string{}, Settings: map[string]string{}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*RunParams){
		func(p *RunParams) { p.JobID = "../escape" },
		func(p *RunParams) { p.Tool = "" },
		func(p *RunParams) { p.Action = "RUN" },
		func(p *RunParams) { p.Inputs = nil },
		func(p *RunParams) { p.Settings = nil },
		func(p *RunParams) { p.Inputs = map[string][]string{"text": nil} },
		func(p *RunParams) { p.Inputs = map[string][]string{"text": {strings.Repeat("x", 8193)}} },
		func(p *RunParams) { p.Inputs = map[string][]string{"text": {"secret\x00"}} },
		func(p *RunParams) {
			p.Inputs = map[string][]string{"text": make([]string, 256)}
			for i := range p.Inputs["text"] {
				p.Inputs["text"][i] = strings.Repeat("x", 8192)
			}
		},
	} {
		p := valid
		mutate(&p)
		if p.Validate() == nil {
			t.Fatalf("accepted %#v", p)
		}
	}
	for _, p := range []Progress{
		{JobID: "stale"}, {JobID: valid.JobID, Done: -1}, {JobID: valid.JobID, Done: math.Inf(1)},
		{JobID: valid.JobID, Done: math.NaN()}, {JobID: valid.JobID, Done: 2, Total: 1},
	} {
		if p.Validate(valid.JobID) == nil {
			t.Fatalf("accepted invalid progress: %#v", p)
		}
	}
	var p RunParams
	if err := DecodePayload([]byte(`{"job_id":"run-one","TOOL":"echo"}`), &p); !errors.Is(err, ErrProtocol) {
		t.Fatalf("case alias: %v", err)
	}
	if err := DecodePayload([]byte(`{}`), nil); !errors.Is(err, ErrProtocol) {
		t.Fatalf("nil destination: %v", err)
	}
	var ptr *RunParams
	if err := DecodePayload([]byte(`{}`), ptr); !errors.Is(err, ErrProtocol) {
		t.Fatalf("nil pointer destination: %v", err)
	}
	failure := &RPCError{Code: -32000, Message: "private credential"}
	if strings.Contains(failure.Error(), "private") {
		t.Fatal("error string leaks remote text")
	}
}

func TestRPCFrameLimitWithoutDelimiter(t *testing.T) {
	// A live pipe must fail at the bound, not wait for a newline/EOF or an
	// additional full bufio buffer. This caught the original ReadSlice deadlock.
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	written := make(chan error, 1)
	go func() {
		_, err := writer.Write(bytes.Repeat([]byte("x"), MaxMessageBytes))
		written <- err
	}()
	if _, err := ReadMessage(bufio.NewReader(reader)); !errors.Is(err, ErrProtocol) {
		t.Fatalf("over-limit live frame: %v", err)
	}
	reader.Close()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
}

func FuzzDecodeRPC(f *testing.F) {
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		m, err := DecodeMessage(data)
		if err != nil {
			return
		}
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeMessage(raw); err != nil {
			t.Fatalf("accepted message cannot roundtrip: %v", err)
		}
	})
}

func TestRPCValidationRegressions(t *testing.T) {
	// InspectParams: nil Inputs rejected
	if err := (InspectParams{Tool: "echo"}).Validate(); !errors.Is(err, ErrProtocol) {
		t.Fatalf("expected ErrProtocol for nil InspectParams.Inputs, got %v", err)
	}

	// InspectResult: duplicate option labels allowed (playlists), invalid fields/URLs/paths rejected
	okInspect := InspectResult{
		Fields: map[string]InspectFieldUpdate{
			"items": {
				Options: []SurfaceOption{
					{Label: "Track", Value: "v1"},
					{Label: "Track", Value: "v2"},
				},
				Value: "v1",
			},
		},
		Preview: &InspectPreview{
			Title:        "Playlist",
			ThumbnailURL: "https://i.ytimg.com/vi/abc/hqdefault.jpg",
		},
		HelperStatus: map[string]HelperStatus{
			"ytdlp": {Found: true, Path: "/usr/local/bin/yt-dlp", Version: "2026.1.1"},
		},
	}
	if err := okInspect.Validate(); err != nil {
		t.Fatalf("expected valid InspectResult, got %v", err)
	}

	badInspects := []InspectResult{
		{Fields: map[string]InspectFieldUpdate{"BAD": {}}},
		{Fields: map[string]InspectFieldUpdate{"f": {Options: []SurfaceOption{{Label: "", Value: "v"}}}}},
		{Metadata: map[string]string{"BAD": "v"}},
		{Preview: &InspectPreview{ThumbnailURL: "https://localhost/thumb.jpg"}},
		{CommandPreview: "echo \x00"},
		{HelperStatus: map[string]HelperStatus{"BAD": {}}},
	}
	for i, bad := range badInspects {
		if err := bad.Validate(); !errors.Is(err, ErrProtocol) {
			t.Fatalf("badInspects[%d]: expected ErrProtocol, got %v", i, err)
		}
	}

	// RunResult: non-absolute or unclean output paths rejected
	for _, out := range []string{"relative/out.txt", "/tmp/../etc/passwd"} {
		r := RunResult{JobID: "job-1", Outputs: []string{out}, Summary: "done"}
		if err := r.Validate("job-1"); !errors.Is(err, ErrProtocol) {
			t.Fatalf("expected ErrProtocol for output %q, got %v", out, err)
		}
	}
}

func TestWriteMessageEnvelopeAndReadMessageSplit(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMessage(&buf, Message{JSONRPC: "1.0", Method: "ping", Params: json.RawMessage(`{}`)}); !errors.Is(err, ErrProtocol) {
		t.Fatalf("expected ErrProtocol for bad jsonrpc version, got %v", err)
	}
	if _, err := DecodeMessage([]byte(`{"jsonrpc":"2.0","id":0,"method":"progress","params":{}}`)); !errors.Is(err, ErrProtocol) {
		t.Fatalf("expected ErrProtocol for explicit id:0, got %v", err)
	}

	longMsg := strings.Repeat("a", 5000)
	params, _ := json.Marshal(map[string]string{"text": longMsg})
	want := Message{JSONRPC: "2.0", ID: 7, Method: "echo", Params: params}
	if err := WriteMessage(&buf, want); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
	got, err := ReadMessage(bufio.NewReaderSize(&buf, 256))
	if err != nil {
		t.Fatalf("ReadMessage across multiple buffers: %v", err)
	}
	if got.ID != want.ID || got.Method != want.Method || !bytes.Equal(got.Params, want.Params) {
		t.Fatalf("roundtrip mismatch: got %+v, want %+v", got, want)
	}
}

func TestInspectResultValidateTable(t *testing.T) {
	tooManyFields := make(map[string]InspectFieldUpdate, 65)
	for i := 0; i < 65; i++ {
		tooManyFields[fmt.Sprintf("f_%d", i)] = InspectFieldUpdate{}
	}
	tooManyMeta := make(map[string]string, 65)
	for i := 0; i < 65; i++ {
		tooManyMeta[fmt.Sprintf("m_%d", i)] = "v"
	}
	tooManyHelpers := make(map[string]HelperStatus, 17)
	for i := 0; i < 17; i++ {
		tooManyHelpers[fmt.Sprintf("h_%d", i)] = HelperStatus{}
	}
	tooManyPreviewMeta := make([]string, 257)
	for i := range tooManyPreviewMeta {
		tooManyPreviewMeta[i] = "m"
	}
	tooManyOptions := make([]SurfaceOption, 513)
	for i := range tooManyOptions {
		tooManyOptions[i] = SurfaceOption{Label: "L", Value: fmt.Sprintf("v%d", i)}
	}

	cases := []struct {
		name string
		res  InspectResult
	}{
		{"preview_title_ctrl", InspectResult{Preview: &InspectPreview{Title: "bad\x00title"}}},
		{"preview_title_oversize", InspectResult{Preview: &InspectPreview{Title: strings.Repeat("a", 513)}}},
		{"preview_subtitle_ctrl", InspectResult{Preview: &InspectPreview{Subtitle: "bad\x07sub"}}},
		{"preview_subtitle_oversize", InspectResult{Preview: &InspectPreview{Subtitle: strings.Repeat("a", 513)}}},
		{"preview_meta_ctrl", InspectResult{Preview: &InspectPreview{Meta: []string{"bad\x01meta"}}}},
		{"preview_meta_oversize", InspectResult{Preview: &InspectPreview{Meta: []string{strings.Repeat("a", 513)}}}},
		{"preview_meta_too_many", InspectResult{Preview: &InspectPreview{Meta: tooManyPreviewMeta}}},
		{"preview_thumb_http", InspectResult{Preview: &InspectPreview{ThumbnailURL: "http://example.com/a.png"}}},
		{"preview_thumb_loopback", InspectResult{Preview: &InspectPreview{ThumbnailURL: "https://127.0.0.1/a.png"}}},
		{"preview_thumb_userinfo", InspectResult{Preview: &InspectPreview{ThumbnailURL: "https://user:pass@example.com/a.png"}}},
		{"fields_too_many", InspectResult{Fields: tooManyFields}},
		{"fields_options_too_many", InspectResult{Fields: map[string]InspectFieldUpdate{"f": {Options: tooManyOptions}}}},
		{"fields_empty_option_value", InspectResult{Fields: map[string]InspectFieldUpdate{"f": {Options: []SurfaceOption{{Label: "L", Value: ""}}}}}},
		{"fields_value_ctrl", InspectResult{Fields: map[string]InspectFieldUpdate{"f": {Value: "v\x00"}}}},
		{"fields_info_ctrl", InspectResult{Fields: map[string]InspectFieldUpdate{"f": {Info: "i\x00"}}}},
		{"metadata_too_many", InspectResult{Metadata: tooManyMeta}},
		{"metadata_value_oversize", InspectResult{Metadata: map[string]string{"k": strings.Repeat("x", 2049)}}},
		{"metadata_value_ctrl", InspectResult{Metadata: map[string]string{"k": "v\x00"}}},
		{"helpers_too_many", InspectResult{HelperStatus: tooManyHelpers}},
		{"helpers_path_ctrl", InspectResult{HelperStatus: map[string]HelperStatus{"h": {Path: "/usr/bin/a\x00"}}}},
		{"helpers_version_ctrl", InspectResult{HelperStatus: map[string]HelperStatus{"h": {Version: "1.0\x00"}}}},
		{"helpers_message_ctrl", InspectResult{HelperStatus: map[string]HelperStatus{"h": {Message: "msg\x00"}}}},
		{"logs_too_many", InspectResult{Logs: make([]string, 513)}},
		{"error_ctrl", InspectResult{Error: "err\x00"}},
	}
	for _, tc := range cases {
		if err := tc.res.Validate(); !errors.Is(err, ErrProtocol) {
			t.Fatalf("%s: expected ErrProtocol, got %v", tc.name, err)
		}
	}
}
