//go:build darwin && cgo

package integration

import (
	"testing"

	"orb.local/core/application"
)

// Freeze the schedules separately from the dialogue. No target coordinates
// or evaluation instructions are passed to the packaged daemon.
var routes = []scenario{
	{"lighting", application.English, false, []turn{
		{"Draw an unlabelled stage lighting plan, a 4 column by 4 row grid of alternating gray and mint squares.", "create"},
		{"Add just two lamps using literal symbols. A violet (purple) diamond ♦ at A4 and a yellow circle ● at D1. A1 is bottom left.", "pair"},
		{"Slide the diamond two spaces to the right.", "move"},
		{"Take the other lamp to the diamond's spot only if vacant. No overlap or removals.", "blocked"},
		{"Why didn't that work?", "still"},
		{"Quick detour. How many seconds in three minutes?", "still"},
		{"Now what is a fifth of that?", "still"},
		{"Back to lighting. Move the lamp that couldn't move to the cell directly below the diamond instead.", "move"},
		{"Leave the light positions alone. Where is each one now?", "still"},
		{"Slide the upper one to the top left corner.", "move"},
		{"Undo just that last displacement by sliding the same light back.", "move"},
		{"Summarize their current colors and positions without touching them.", "still"},
	}},
	{"itinerary", application.SimplifiedChinese, false, []turn{
		{"请在桌面上画一张四列四行的路线图，薄荷绿和灰色交替的方格，不用文字。", "create"},
		{"左下角为A1。只放两个标志，A1放红色的飞机✈，D4放蓝色的电话☎，照用给出的符号。", "pair"},
		{"让飞机向右平移一格。", "move"},
		{"接下来沿刚才的方向再走一格。", "move"},
		{"先别动它。刚才走的是哪个标志？", "still"},
		{"顺便算一下，十五加上九。", "still"},
		{"回到路线图，把电话平移到飞机正上方相邻的一格。", "move"},
		{"能不能把飞机放到电话现在的位置？如果占用了就不要动。", "blocked"},
		{"怎么回事？", "still"},
		{"那就把飞机移到电话左边紧挨着的格子。", "move"},
		{"再往左一步。", "move"},
		{"报出两个标志的位置和颜色，保持不动。", "still"},
	}},
}

func TestInstalledRoutes(t *testing.T) { installedTrials(t, routes) }
