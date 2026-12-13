package copy

import (
	"testing"

	"orb.local/core/domain"
)

// TestPluginCopy names every contribution and permission kind in both
// languages, so a new kind in the contract cannot reach the window unnamed.
func TestPluginCopy(t *testing.T) {
	kinds := []domain.ContributionKind{
		domain.ContributeSkill, domain.ContributeConnector, domain.ContributePrompt, domain.ContributePatch,
		domain.ContributeHook, domain.ContributeTrigger, domain.ContributeAgent, domain.ContributeContext,
		domain.ContributeIntent, domain.ContributeCard, domain.ContributePage, domain.ContributeBlock,
		domain.ContributeTool, domain.ContributeTheme, domain.ContributeEval,
	}
	perms := []domain.PermissionKind{
		domain.PermitNetwork, domain.PermitRead, domain.PermitWrite, domain.PermitExec, domain.PermitFeed,
		domain.PermitSpeak, domain.PermitSettings, domain.PermitHarness, domain.PermitWindow, domain.PermitSecrets,
	}
	var keys []Key
	for _, k := range kinds {
		keys = append(keys, Adds(k))
	}
	for _, p := range perms {
		keys = append(keys, Can(p))
	}
	for _, k := range keys {
		if _, ok := en[k]; !ok {
			t.Errorf("no English for %s", k)
		}
		if _, ok := zh[k]; !ok {
			t.Errorf("no Chinese for %s", k)
		}
	}
}
