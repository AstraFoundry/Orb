package plugins

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/connector"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// connectors is the Connectors tab: the tool servers Orb can call, each by
// its own MCP icon, with what it runs and whether it runs here or remotely.
func connectors(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	list := store.State.Connectors
	if len(list) == 0 {
		kit.Card(c, t).Children(func() {
			kit.EmptyNote(c, t, cat.Text(copy.ConnectorsEmpty), cat.Text(copy.ConnectorsEmptyDetail))
		})
		return
	}
	kit.Rows(c, t, func() {
		for _, k := range list {
			connectorRow(c.Key(string(k.ID)), t, store, cat, k)
		}
	})
}

func connectorRow(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, k domain.Connector) {
	r := kit.Row(c)
	r.Children(func() {
		connector.Tile(c, t, k, 36)
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, k.Name).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text)
				sunbeam.Badge(c, cat.Text(pick(k.Transport == "stdio" || k.Transport == "", copy.ConnectorLocal, copy.ConnectorRemote)))
			})
			if k.Summary != "" {
				ui.Text(c, k.Summary).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…")
			}
		})
		del := kit.Ghost(c, t, icons.Trash, cat.Text(copy.ConnectorRemove)).OnClick(func() { _ = store.Orb.RemoveConnector(k.ID) })
		del.Opacity(del.AnimateTo("shown", pick(r.Hovered() || del.Focused(), float32(1), 0), theme.Quick))
	})
}
