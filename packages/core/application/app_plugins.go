package application

import (
	"encoding/json"
	"errors"

	"orb.local/core/domain"
)

// errNoPlugins is what the legacy in-process App says to plugin calls:
// plugins run in orbd (ADR 031), which the desktop reaches through orbclient.
var errNoPlugins = errors.New("plugins run in the Orb daemon")

func (a *App) InstallPlugin(string) error                             { return errNoPlugins }
func (a *App) EnablePlugin(domain.PluginID, bool) error               { return errNoPlugins }
func (a *App) ReloadPlugin(domain.PluginID) error                     { return errNoPlugins }
func (a *App) RollbackPlugin(domain.PluginID, int) error              { return errNoPlugins }
func (a *App) RemovePlugin(domain.PluginID) error                     { return errNoPlugins }
func (a *App) ConfigurePlugin(domain.PluginID, json.RawMessage) error { return errNoPlugins }
func (a *App) RunViewAction(domain.PluginID, string, domain.ViewAction) error {
	return errNoPlugins
}
func (a *App) CallViewAction(domain.PluginID, string, domain.ViewAction) (json.RawMessage, error) {
	return nil, errNoPlugins
}
func (a *App) UndoChange(domain.ChangeID) error { return errNoPlugins }
