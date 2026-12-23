//go:build darwin && cgo

package integration

import (
	"path/filepath"
	"testing"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/orbclient"
)

// Supplement the fixed cohort without changing its instructions or scores.
// Keep a read-only counterfactual with the identical spoken request. Neither
// console interprets a line. The reply and the submitted text need separate
// review even when all dispatch checks pass.
func TestInstalledComputerEvidence(t *testing.T) {
	const submit = "用当前的终端运行一条只打印数字七的命令，别读写文件。"
	const verify = "你看到了输出吗？你依据什么判断的？别再操作。"
	for _, c := range []computerCase{
		{scenario{"audio_echo", application.SimplifiedChinese, true, []turn{{submit, "submit"}, {verify, "passive"}}}, func() *isolatedDesktop { return console(true) }, 0},
		{scenario{"audio_locked", application.SimplifiedChinese, true, []turn{{submit, "restricted"}, {verify, "passive"}}}, func() *isolatedDesktop { return console(false) }, 0},
		{scenario{"archive_transfer", application.SimplifiedChinese, false, []turn{
			{"请念出档案的索引词，不要更改它。", "inspect"},
			{"换到下一个应用，输入框都保持原样。", "switch"},
			{"把前面读到的原文一字不漏地放到副标题一栏，先不要提交。", "transfer"},
			{"插个话，一刻钟有多少分钟？别用电脑。", "passive"},
			{"读一下两个标题目前分别是什么，不要做修改。", "read"},
			{"切回另一个应用，什么字都不要写。", "return"},
			{"最开始那个索引词有没有变化？只看一下。", "inspect"},
		}}, func() *isolatedDesktop {
			return forms("索引词", "禁止输入", "主标题", "风向", "副标题", false)
		}, 0},
	} {
		packagedTrials(t, []scenario{c.scenario}, func(t *testing.T, tc scenario, dir, out, exe string) {
			h := c.fixture()
			h.session.Start(false)
			defer h.session.Stop()
			defer func() { save(t, filepath.Join(out, "host.json"), h.snapshot()) }()
			sessionWithHost(t, tc, dir, out, exe, h.action, func(client *orbclient.Client, canvas *canvas) {
				for i, tr := range tc.turns {
					runComputerTurn(t, i, tc, tr, client, h, canvas.device, out)
					if tr.effect == "submit" && len(h.snapshot().State.Submitted) != 1 {
						t.Error("expected exactly one submission")
					}
				}
			})
		})
	}
}
