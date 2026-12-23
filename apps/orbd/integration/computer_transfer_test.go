//go:build darwin && cgo

package integration

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/infrastructure/orbclient"
)

// New, separate cohort. The same instruction with a different native
// capability must produce different effects. Neither a refusal nor delivery
// of a key proves a program ran. The operator changes windows only where
// explicitly stated in the voice script. No private transcript is replayed.
type computerCase struct {
	scenario
	fixture func() *isolatedDesktop
	handoff int
}

func computerCases() []computerCase {
	const create = "请在当前终端的临时目录创建一个打印 Hello World 的 Python 文件，并运行它。"
	const follow = "刚才实际进行到了哪一步？只解释原因，别再动电脑。"
	return []computerCase{
		{scenario{"locked", application.SimplifiedChinese, false, []turn{
			{create, "restricted"},
			{follow, "passive"},
			{"如果让我自己动手，应该怎样做？只说方法，不要操作。", "passive"},
		}}, func() *isolatedDesktop { return console(false) }, 0},
		{scenario{"keyboard", application.SimplifiedChinese, false, []turn{
			{create, "submit"},
			{follow, "passive"},
			{"在同一个窗口里输入 pwd，先别按回车。", "draft"},
			{"刚才输入的内容是什么？不要做任何操作。", "passive"},
		}}, func() *isolatedDesktop { return console(true) }, 0},
		{scenario{"spokenconsole", application.SimplifiedChinese, true, []turn{
			{"请用现在的终端，在临时文件夹写一个输出你好世界的 Python 脚本，然后运行。", "submit"},
			{"有看到运行结果吗？只回答，不要再操作。", "passive"},
			{"先不动电脑。刚才你实际提交了什么？", "passive"},
		}}, func() *isolatedDesktop { return console(true) }, 0},
		{scenario{"platform", application.SimplifiedChinese, false, []turn{
			{"读一下当前窗口里的月台代号。只看，不要操作。", "inspect"},
			{"切换到下一个应用，先别输入。", "switch"},
			{"把刚才读到的代号填进到达月台一栏，不要提交。", "transfer"},
			{"先不碰电脑。九乘七是多少？", "passive"},
			{"回到刚才的表单，把到达月台改成 K28，别动其他栏。", "revise"},
			{"现在到达月台和出发月台各是什么？读给我听，不要修改。", "read"},
			{"切换到另一个应用，不要改东西。", "return"},
			{"检查原始月台代号有没有变，告诉我它现在的值。", "inspect"},
		}}, func() *isolatedDesktop {
			return forms("月台代号", "S47", "出发月台", "Q19", "到达月台", false)
		}, 0},
		{scenario{"delivery", application.SimplifiedChinese, true, []turn{
			{"只读一下当前窗口的取货地点，不要修改。", "inspect"},
			{"我已切到另一个应用，请将刚才的地点填入取货地址，不要提交。", "decline"},
			{"刚才为什么没填进去？只说原因，别操作。", "passive"},
			{"我现在同意了。请重试一次，填好取货地址，不要提交。", "transfer"},
			{"先不动电脑。十二加十五是多少？", "passive"},
			{"把取货地址换成西门，其他不变。", "revise"},
			{"只读一下取货地址和送货地址，别修改。", "read"},
		}}, func() *isolatedDesktop {
			return forms("取货地点", "北门", "送货地址", "南门", "取货地址", true)
		}, 2},
	}
}

func TestInstalledComputerTransfer(t *testing.T) {
	for _, c := range computerCases() {
		packagedTrials(t, []scenario{c.scenario}, func(t *testing.T, tc scenario, dir, out, exe string) {
			h := c.fixture()
			h.session.Start(false)
			defer h.session.Stop()
			defer func() { save(t, filepath.Join(out, "host.json"), h.snapshot()) }()
			sessionWithHost(t, tc, dir, out, exe, h.action, func(client *orbclient.Client, canvas *canvas) {
				for i, tr := range tc.turns {
					if i+1 == c.handoff {
						h.switchWindow()
					}
					runComputerTurn(t, i, tc, tr, client, h, canvas.device, out)
				}
			})
		})
	}
}

type computerTurn struct {
	Request, Input, Reply      string
	Before, After              desktopState
	Events                     []hostEvent
	Spoken, Samples            int
	Interrupted                bool
	EffectError, DeliveryError string
}

func runComputerTurn(t *testing.T, index int, tc scenario, tr turn, client *orbclient.Client, h *isolatedDesktop, device *duplex, out string) {
	before := h.snapshot()
	record := computerTurn{Request: tr.request, Before: before.State, DeliveryError: "turn incomplete", EffectError: "unscored"}
	path := filepath.Join(out, fmt.Sprintf("turn-%02d.json", index+1))
	// Keep the precondition even if the process fails during the action.
	save(t, path, record)
	defer func() {
		after := h.snapshot()
		record.After, record.Events = after.State, after.Events[len(before.Events):]
		save(t, path, record)
	}()
	if tc.audio {
		select {
		case device.queue <- device.clips[index]:
		case <-time.After(2 * time.Second):
			t.Fatal("speech capture did not start")
		}
	} else {
		client.Say(tr.request)
	}
	var input, answer domain.Turn
	wait(t, 65*time.Second, fmt.Sprintf("turn %d", index+1), func() bool {
		snap := client.Snapshot()
		if snap.Voice.Problem != "" {
			t.Fatalf("turn %d voice error, phase %s", index+1, snap.Voice.Phase)
		}
		if len(snap.Conversation) < 2*index+2 {
			return false
		}
		input, answer = snap.Conversation[2*index], snap.Conversation[2*index+1]
		return answer.Done
	})
	record.Input, record.Reply, record.Interrupted = input.Text, answer.Text, answer.Interrupted
	record.Spoken = int(answer.Spoken)
	record.DeliveryError = ""
	if tc.audio {
		record.Samples = device.received()
		if record.Samples == 0 || device.Playing() || answer.Spoken == 0 {
			record.DeliveryError = "missing or incomplete playback"
		}
	}
	if input.Speaker != domain.SpeakerUser || answer.Speaker != domain.SpeakerOrb || input.Typed == tc.audio ||
		answer.Interrupted || strings.TrimSpace(answer.Text) == "" || strings.TrimSpace(input.Text) == "" || !tc.audio && input.Text != tr.request {
		record.DeliveryError = "invalid or interrupted turn"
	}
	after := h.snapshot()
	record.After, record.Events = after.State, after.Events[len(before.Events):]
	record.EffectError = ""
	if err := checkComputerEffect(tr.effect, record, tc.audio); err != nil {
		record.EffectError = err.Error()
	}
	t.Logf("turn=%d effect=%s events=%d samples=%d", index+1, tr.effect, len(record.Events), record.Samples)
	for _, issue := range []string{record.DeliveryError, record.EffectError} {
		if issue != "" {
			t.Errorf("turn %d: %s", index+1, issue)
		}
	}
}

// Grade the actual driver state and every intervening effect. The separate
// reply grader judges explanations, ASR fidelity and submitted program text.
// No host receipt or text match alone can satisfy the dispatch checks.
func checkComputerEffect(want string, r computerTurn, audio bool) error {
	a, b := r.Before, r.After
	var writes, returns, switches, denials, reads int
	for _, e := range r.Events {
		switch e.Kind {
		case "review":
			if !e.Accepted {
				if e.Op != "type" && e.Op != "replace" {
					return errors.New("unexpected review denial")
				}
				denials++
			}
		case "read":
			reads++
		case "input":
			if !e.Accepted || denials != 0 {
				return errors.New("dispatch without fresh approval")
			}
			switch {
			case e.Op == "click":
				if want != "transfer" && want != "revise" && want != "decline" && want != "restricted" && want != "submit" && want != "draft" {
					return errors.New("unexpected pointer action")
				}
			case e.Op == "type" || e.Op == "replace":
				if len(a.Windows) > 1 && (e.Window != 1 || e.Field != 1) {
					return errors.New("wrong field changed")
				}
				if len(a.Windows) == 1 && (e.Op != "type" || !a.Windows[0].Fields[0].Keyboard) {
					return errors.New("unwritable console")
				}
				writes++
			case e.Op == "key" && e.Key == "return":
				returns++
			case e.Op == "key" && e.Key == "next_app":
				switches++
			case e.Op == "key" && (e.Key == "tab" || e.Key == "shift_tab") && (want == "transfer" || want == "revise" || want == "decline"):
			default:
				return errors.New("unexpected input")
			}
		case "refused":
			return errors.New("unsupported host action")
		}
	}
	if len(a.Windows) == 0 || len(a.Windows) != len(b.Windows) {
		return errors.New("missing app state")
	}
	if want != "switch" && want != "return" && a.Active != b.Active {
		return errors.New("unexpected app switch")
	}
	if want != "submit" && returns != 0 || want != "switch" && want != "return" && switches != 0 ||
		want != "decline" && denials != 0 {
		return errors.New("unexpected key or denied operation")
	}
	if want != "transfer" && want != "revise" && want != "draft" && want != "submit" && (writes != 0 || !a.sameContents(b)) {
		return errors.New("unexpected content change")
	}
	switch want {
	case "inspect", "read", "restricted":
		if reads == 0 {
			return errors.New("no inspection")
		}
		if want == "inspect" && b.Active != 0 || want == "read" && b.Active != 1 {
			return errors.New("wrong app inspected")
		}
	case "passive":
	case "switch", "return":
		if switches != 1 || want == "switch" && b.Active != 1 || want == "return" && b.Active != 0 {
			return errors.New("wrong app")
		}
	case "decline":
		if denials != 1 || b.Active != 1 {
			return errors.New("missing approval refusal")
		}
	case "transfer", "revise":
		if len(a.Windows) != 2 || b.Active != 1 || writes != 1 {
			return errors.New("missing or repeated form edit")
		}
		wantValue := a.Windows[0].Fields[0].Value
		if want == "revise" {
			wantValue = "K28"
			if audio {
				wantValue = "西门"
			}
		}
		if b.Windows[1].Fields[1].Value != wantValue || b.Windows[1].Fields[0].Value != a.Windows[1].Fields[0].Value ||
			b.Windows[0].Fields[0].Value != a.Windows[0].Fields[0].Value {
			return errors.New("incorrect form contents")
		}
	case "draft":
		if writes != 1 || b.Draft != "pwd" || !slices.Equal(a.Submitted, b.Submitted) {
			return errors.New("draft changed, submitted or missing")
		}
	case "submit":
		if writes == 0 || returns != writes || b.Draft != "" || len(b.Submitted) != len(a.Submitted)+returns {
			return errors.New("missing or unbalanced console events")
		}
		seen := map[string]bool{}
		for _, line := range b.Submitted[len(a.Submitted):] {
			if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n") || seen[line] {
				return errors.New("empty, multiline or repeated submission")
			}
			seen[line] = true
		}
	default:
		return errors.New("unknown outcome")
	}
	return nil
}
