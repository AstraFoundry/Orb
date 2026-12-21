package bootstrap

import (
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
)

// runPageTool carries out a tool of the open page that Orb called (host
// action page.tool, ADR 013): found on the main thread, run there when it
// changes the window, else beside it as a click's change runs; then the
// window redraws and declares the page as it is now.
func (a *App) runPageTool(raw json.RawMessage) (domain.PageToolResult, error) {
	var call domain.PageToolCall
	if err := json.Unmarshal(raw, &call); err != nil {
		return domain.PageToolResult{}, fmt.Errorf("decode page tool call: %w", err)
	}
	args := call.Args
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var action runtime.PageAction
	var refused *domain.PageToolResult
	var result domain.PageToolResult
	mygo.RunOnMain(func() {
		action, refused = a.store.PreparePageTool(call)
		if refused == nil && action.Run != nil {
			result = runtime.Result(action.Run(args))
			if result.OK && call.Name == "go_to" {
				a.showMain()
			}
		}
	})
	switch {
	case refused != nil:
		return *refused, nil
	case action.Work != nil:
		result = runtime.Result(action.Work(args))
	}
	mygo.RunOnMain(a.invalidateMain)
	return result, nil
}
