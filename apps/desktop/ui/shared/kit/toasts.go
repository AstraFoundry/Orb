package kit

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/icons"
)

// Toasts shows the window's toasts (Context.AddToast) the way Sunbeam's
// Toasts does, as raised notes at the bottom end of the window, and adds the
// toast's action button (MyGo's Toast.Action, as Undo), which Sunbeam's
// version leaves out. Keep the two in step: sizes, radius and dot are
// Sunbeam's (design/packages/mygo/sunbeam/overlays.go).
func Toasts(c *ui.Context, closeLabel string) ui.Element {
	p := sunbeam.Colors(c)
	return ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Absolute().Right(24).Bottom(24).Gap(10).Width(352)
		for _, t := range toasts {
			toast := ui.ToastBase(c, t)
			root := toast.Root.Row().Gap(12).Padding(14, 14).AlignItems(ui.Start)
			sunbeam.PanelSurface(c, root)
			root.Radius(22)
			root.Children(func() {
				sunbeam.Layer(sunbeam.Raised, func() {
					if dot := toastDot(p, t.Type); dot != nil {
						ui.Box(c).Size(8, 8).Radius(4).Background(*dot).Margin(6, 0, 0, 0)
					}
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, t.Title).FontSize(sunbeam.TypeBodySM.Size).FontWeight(500)
						if t.Description != "" {
							ui.Text(c, t.Description).FontSize(sunbeam.TypeBodySM.Size).TextColor(p.MutedForeground)
						}
					})
					if t.Action != "" {
						act := toast.ActionButton().Height(28).PaddingX(12).Radius(14).Center().Cursor(ui.CursorPointer).
							Background(p.FlatFace).TextColor(p.Foreground).FontSize(sunbeam.TypeBodySM.Size).FontWeight(500)
						if act.Hovered() {
							act.Background(p.FlatFaceHover)
						}
						act.Children(func() { ui.Text(c, t.Action) })
					}
					close := toast.CloseButton().Size(28, 28).Radius(14).Center().Label(closeLabel).
						TextColor(p.MutedForeground).Cursor(ui.CursorPointer)
					if close.Hovered() {
						close.Background(p.FlatFaceHover)
					}
					close.Children(func() { ui.Icon(c, icons.X).Size(14, 14) })
				})
			})
		}
	})
}

func toastDot(p *sunbeam.Palette, kind string) *ui.Color {
	switch kind {
	case "success":
		return &p.Success
	case "error", "danger":
		return &p.Danger
	case "info":
		return &p.Info
	}
	return nil
}
