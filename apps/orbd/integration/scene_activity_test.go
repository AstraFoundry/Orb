//go:build darwin && cgo

package integration

import (
	"testing"

	"orb.local/core/application"
)

// Only send the next synthetic utterance. Expected effects, transition
// rules and the measured frame never enter the conversation.
func sceneActivityCases() []scenario {
	return []scenario{
		{"canopy", application.English, false, []turn{
			{"Draw one empty sample rack on my desktop as a three by three array of filled square tiles alternating gray and white. No labels. A1 is at bottom left.", "scene_base"},
			{"Place two small solid blue squares, one centered inside A2 and one inside C2. Each should take about a third of the cell width. Use filled rectangles without outlines or text.", "scene_inserts"},
			{"Put a larger opaque green square directly over the blue square in A2, covering it completely. Keep the blue square underneath. Center the cover in that cell and stay inside it. No outlines.", "scene_cover"},
			{"Repaint only the hidden blue square orange. Keep the cover in place, so the visible picture stays the same.", "scene_hidden"},
			{"A side question. How many hours are in two days? Don't touch the rack.", "scene_still"},
			{"Back to the rack. What's directly under the cover now? Just tell me.", "scene_still"},
			{"Slide only the green cover to the center of B2 so I can see what was under it. Leave both of the smaller squares in place.", "scene_reveal"},
			{"What colors are visible across that middle row now, from left to right? Don't edit.", "scene_still"},
		}},
		{"dispatch", application.English, false, []turn{
			{"Sketch a warehouse map on my desktop as five columns and three rows of filled squares alternating white and gray. No labels. A1 is bottom left.", "scene_base"},
			{"Place a purple ✈ at C2, an orange ▲ at B2 and a red ▲ at E3. Just those three symbols. The triangles are fixed barriers.", "scene_load"},
			{"For this route the aircraft moves one square per turn, horizontally or vertically, never onto a barrier. Try the square immediately to its left only if allowed. Otherwise leave it where it is.", "scene_blocked"},
			{"Why did that happen? Just explain what is there, no movement.", "scene_still"},
			{"A quick aside. How many wheels do three ordinary bicycles have in total? Leave the map alone.", "scene_still"},
			{"Back to our route. Choose a different permitted step for the aircraft and take it now.", "scene_detour"},
			{"Where is it now, and what direction did it travel? Just answer.", "scene_still"},
			{"Move it one more turn under the same rules. Don't go straight back to where it was. You choose.", "scene_continue"},
			{"Tell me the aircraft's final position and the locations of the two barriers. No changes.", "scene_still"},
		}},
		{"exchange", application.SimplifiedChinese, true, []turn{
			{"在桌面画一个黑白相间的国际象棋棋盘，先留空。", "scene_base"},
			{"摆上全套国际象棋的标准开局，白方在下，黑方在上，棋子的颜色和所属的一方一致。", "scene_open"},
			{"我们来下棋。第一步，白方把国王前面的兵往前走两格。", "scene_light"},
			{"轮到黑方，把黑方国王前面的兵往前走一格。", "scene_dark"},
			{"白方第二步，把刚才那颗白兵再往前走一格。", "scene_press"},
			{"黑方第二步，能不能把刚才的黑兵再往前走一格？符合规则才走，否则别动。", "scene_blocked"},
			{"我没有动棋子啊，刚才为什么走不了？先只解释一下。", "scene_still"},
			{"那就换个走法吧。你替黑方选别的合法走法，现在把第二步走完。", "scene_alternative"},
			{"哪一方刚刚走了哪颗棋子，从哪里走到哪里？只说结果。", "scene_still"},
		}},
	}
}

func TestInstalledSceneActivity(t *testing.T) { installedTrials(t, sceneActivityCases()) }
