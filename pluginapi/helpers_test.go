package pluginapi

import "context"

type stubLiveApp struct {
	onOpen     func(ctx context.Context, p UIOpenParams, s *UISession) (UITree, error)
	onEvent    func(ctx context.Context, ev UIEvent, s *UISession) error
	onClose    func(ctx context.Context) error
	events     []UIEvent
	closeCalls int
}

func (a *stubLiveApp) Open(ctx context.Context, p UIOpenParams, s *UISession) (UITree, error) {
	if a.onOpen != nil {
		return a.onOpen(ctx, p, s)
	}
	return UITree{Root: UINode{ID: "root", Kind: UINodeColumn}}, nil
}

func (a *stubLiveApp) Event(ctx context.Context, ev UIEvent, s *UISession) error {
	a.events = append(a.events, ev)
	if a.onEvent != nil {
		return a.onEvent(ctx, ev, s)
	}
	return nil
}

func (a *stubLiveApp) Close(ctx context.Context) error {
	a.closeCalls++
	if a.onClose != nil {
		return a.onClose(ctx)
	}
	return nil
}

func findNode(root UINode, id string) (UINode, bool) {
	if root.ID == id {
		return root, true
	}
	for _, ch := range root.Children {
		if found, ok := findNode(ch, id); ok {
			return found, true
		}
	}
	return UINode{}, false
}

func countNodes(n UINode) int {
	total := 1
	for _, ch := range n.Children {
		total += countNodes(ch)
	}
	return total
}
