package application_test

import (
	"testing"

	"orb.local/core/application/fakes"
	"orb.local/core/domain"
)

func TestConnectorsInStateAndRemove(t *testing.T) {
	w := fakes.NewWorld()
	w.Borrow.ConnectorRows = []domain.Connector{
		{ID: "mcp:context7", Name: "context7", Transport: "stdio", Summary: "npx -y context7", Enabled: true},
		{ID: "mcp:deepwiki", Name: "deepwiki", Transport: "http", Summary: "https://mcp.deepwiki.com/mcp", Enabled: true},
	}
	app := start(t, w)
	got := app.Snapshot().Connectors
	if len(got) != 2 || got[0].ID != "mcp:context7" || got[0].Summary != "npx -y context7" {
		t.Fatalf("connectors = %+v", got)
	}
	if err := app.RemoveConnector("mcp:context7"); err != nil {
		t.Fatal(err)
	}
	got = app.Snapshot().Connectors
	if len(got) != 1 || got[0].ID != "mcp:deepwiki" {
		t.Fatalf("after remove = %+v", got)
	}
	if len(w.Borrow.Removed) != 1 || w.Borrow.Removed[0] != "mcp:context7" {
		t.Fatalf("port remove = %+v", w.Borrow.Removed)
	}
	if err := app.RemoveConnector("mcp:missing"); err == nil {
		t.Fatal("removed a connector that is not there")
	}
	if len(app.Snapshot().Connectors) != 1 {
		t.Fatalf("state changed after a failed remove: %+v", app.Snapshot().Connectors)
	}
}
