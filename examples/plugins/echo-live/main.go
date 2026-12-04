// Echo Live is an independently built sidecar demonstrating downloadable
// custom native UI via pluginapi.ServeLive. It imports only the public SDK.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

type echoLive struct {
	mu       sync.Mutex
	draft    string
	history  []string
	selected string
	cardName string
}

func main() {
	identity := pluginapi.InitializeResult{
		Protocol: pluginapi.Protocol,
		PluginID: "org.example.echo-live",
		Version:  "1.0.0",
	}
	app := &echoLive{
		draft:    "Hello from Live UI!",
		history:  []string{"Ready."},
		selected: "item_0",
	}
	runner := pluginapi.RunnerFunc(func(ctx context.Context, p pluginapi.RunParams, emit func(pluginapi.Progress) error) (pluginapi.RunResult, error) {
		if p.Action != "save_history" {
			return pluginapi.RunResult{}, fmt.Errorf("unknown action %q", p.Action)
		}
		if err := ctx.Err(); err != nil {
			return pluginapi.RunResult{}, err
		}
		lines := app.snapshotHistory()
		outDir := strings.TrimSpace(p.Settings["output_dir"])
		if outDir == "" {
			outDir = os.TempDir()
		}
		if err := os.MkdirAll(outDir, 0755); err != nil {
			return pluginapi.RunResult{}, err
		}
		outPath := filepath.Join(outDir, fmt.Sprintf("echo-live-history-%s.txt", p.JobID))
		content := strings.Join(lines, "\n") + "\n"
		if err := os.WriteFile(outPath, []byte(content), 0644); err != nil {
			return pluginapi.RunResult{}, err
		}
		_ = emit(pluginapi.Progress{JobID: p.JobID, Done: 1, Total: 1, Unit: "actions", Message: "Saved echo log"})
		return pluginapi.RunResult{
			JobID:   p.JobID,
			Outputs: []string{outPath},
			Summary: fmt.Sprintf("Saved %d echo history entries to %s.", len(lines), outPath),
		}, nil
	})
	if err := pluginapi.ServeLive(context.Background(), os.Stdin, os.Stdout, identity, runner, app); err != nil {
		os.Exit(1)
	}
}

func (e *echoLive) snapshotHistory() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.history))
	copy(out, e.history)
	return out
}

func (e *echoLive) Open(_ context.Context, _ pluginapi.UIOpenParams, s *pluginapi.UISession) (pluginapi.UITree, error) {
	s.Logger().Info("echo-live workspace opened", "component", "echo_live")
	e.mu.Lock()
	count := len(e.history)
	e.cardName = "card_0.png"
	tree := e.buildTreeLocked()
	e.mu.Unlock()

	if err := e.writeCard(s.AssetsDir(), "card_0.png", count); err != nil {
		s.Logger().Warn("failed to write initial echo card", "error", err)
	}
	return tree, nil
}

func (e *echoLive) Event(_ context.Context, ev pluginapi.UIEvent, s *pluginapi.UISession) error {
	switch {
	case ev.Node == "input" && ev.Kind == pluginapi.UIEventChange:
		e.mu.Lock()
		e.draft = ev.Value
		e.mu.Unlock()
		return nil
	case (ev.Node == "echo_btn" && ev.Kind == pluginapi.UIEventClick) ||
		(ev.Node == "input" && ev.Kind == pluginapi.UIEventSubmit):
		e.mu.Lock()
		msg := strings.TrimSpace(e.draft)
		if msg == "" {
			e.mu.Unlock()
			return nil
		}
		e.history = append(e.history, msg)
		count := len(e.history)
		e.selected = fmt.Sprintf("item_%d", count-1)
		prevCard := e.cardName
		newCard := fmt.Sprintf("card_%d.png", count)
		e.cardName = newCard
		tree := e.buildTreeLocked()
		e.mu.Unlock()

		if err := e.writeCard(s.AssetsDir(), newCard, count); err != nil {
			s.Logger().Warn("failed to write echo card", "error", err)
		} else if prevCard != "" && prevCard != newCard && s.AssetsDir() != "" {
			_ = os.Remove(filepath.Join(s.AssetsDir(), prevCard))
		}
		s.Logger().Info("echo message added", "component", "echo_live", "count", count)
		return s.Render(tree)
	case ev.Node == "history" && ev.Kind == pluginapi.UIEventSelect:
		e.mu.Lock()
		e.selected = ev.Value
		tree := e.buildTreeLocked()
		e.mu.Unlock()
		return s.Render(tree)
	}
	return nil
}

func (e *echoLive) writeCard(dir, name string, count int) error {
	if dir == "" {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, 240, 80))
	bg := color.RGBA{R: 220, G: 230, B: 213, A: 255}
	accent := color.RGBA{R: 74, G: 93, B: 69, A: 255}
	for y := 0; y < 80; y++ {
		for x := 0; x < 240; x++ {
			c := bg
			if x < 2 || x >= 238 || y < 2 || y >= 78 || (x < 12+count*8 && y >= 32 && y < 48) {
				c = accent
			}
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (e *echoLive) buildTreeLocked() pluginapi.UITree {
	items := make([]pluginapi.UINode, 0, len(e.history))
	for i, text := range e.history {
		items = append(items, pluginapi.UINode{
			ID:    fmt.Sprintf("item_%d", i),
			Kind:  pluginapi.UINodeText,
			Props: mustProps(pluginapi.UITextProps{Text: text}),
		})
	}
	return pluginapi.UITree{
		Root: pluginapi.UINode{
			ID:    "root",
			Kind:  pluginapi.UINodeSplit,
			Props: mustProps(pluginapi.UISplitProps{Axis: "h", Size: 260, Min: 180, Max: 420}),
			Children: []pluginapi.UINode{
				{
					ID:   "left",
					Kind: pluginapi.UINodeScroll,
					Children: []pluginapi.UINode{
						{
							ID:       "history",
							Kind:     pluginapi.UINodeList,
							Props:    mustProps(pluginapi.UIListProps{Selected: e.selected}),
							Children: items,
						},
					},
				},
				{
					ID:    "right",
					Kind:  pluginapi.UINodeColumn,
					Props: mustProps(pluginapi.UIContainerProps{Gap: 12, Padding: 16, Surface: "paper", Border: true}),
					Children: []pluginapi.UINode{
						{ID: "title", Kind: pluginapi.UINodeText, Props: mustProps(pluginapi.UITextProps{Text: "Echo Live Workbench", Variant: "title"})},
						{ID: "input", Kind: pluginapi.UINodeTextInput, Props: mustProps(pluginapi.UITextInputProps{Value: e.draft, Placeholder: "Type something..."})},
						{
							ID:    "actions",
							Kind:  pluginapi.UINodeRow,
							Props: mustProps(pluginapi.UIContainerProps{Gap: 8}),
							Children: []pluginapi.UINode{
								{ID: "echo_btn", Kind: pluginapi.UINodeButton, Props: mustProps(pluginapi.UIButtonProps{Label: "Echo", Variant: "primary"})},
								{ID: "save_btn", Kind: pluginapi.UINodeButton, Props: mustProps(pluginapi.UIButtonProps{Label: "Save Log", Variant: "secondary", Action: "save_history"})},
							},
						},
						{ID: "card", Kind: pluginapi.UINodeImage, Props: mustProps(pluginapi.UIImageProps{Src: "asset:" + e.cardName, Width: 240, Height: 80, Alt: "Echo activity card"})},
					},
				},
			},
		},
	}
}

func mustProps(v any) map[string]json.RawMessage {
	raw, _ := json.Marshal(v)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	return m
}
