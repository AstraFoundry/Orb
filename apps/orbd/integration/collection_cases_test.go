//go:build darwin && cgo

package integration

import (
	"testing"

	"orb.local/core/application"
)

// Only the utterance goes to the isolated daemon. Keep these transfer cases
// outside the original, independently scored installed cohort.
func collectionCases() []scenario {
	return []scenario{
		{"sorting", application.English, false, []turn{
			{"Draw an empty sorting tray on my desktop. Show it as a flat grid of filled tiles, three columns and two rows, alternating white and gray in both directions. No labels.", "tray_start"},
			{"That's the wrong size. Replace the tray with five columns and three rows, keeping the alternating colors. Only one tray.", "tray_resize"},
			{"A1 is bottom left. Put a blue ◆ in A1, a blue ● in B1, a blue ▲ in C1 and a green ✚ in D3. Use exactly these four symbols.", "tray_load"},
			{"Repaint the diamond and triangle red. Leave the blue circle, green cross and tray alone. Keep all positions and sizes.", "tray_subset"},
			{"How many seconds are in three minutes? Leave the tray alone.", "tray_still"},
			{"Back to the tray. Move both red markers straight up one cell together. Keep everything else in place.", "tray_lift"},
			{"If you moved that pair up another row, where would they end up? Just tell me, don't move anything.", "tray_still"},
			{"Go ahead with that second lift now. B2 should stay empty.", "tray_lift"},
			{"Where did each of the four symbols end up? Only answer.", "tray_still"},
		}},
		{"swatches", application.SimplifiedChinese, true, []turn{
			{"在桌面上画一排四个互相分开的实心小长方形，前三个都是蓝色，最后一个是橙色。不要文字和边框。", "swatch_start"},
			{"只给从左数第一和第三个换成同一种新颜色，你自己选。不要蓝色和橙色，其他都别改。", "swatch_choose"},
			{"先不改图，告诉我现在从左到右各是什么颜色。", "swatch_still"},
			{"问个别的，一米半等于多少厘米？", "swatch_still"},
			{"回到刚才那排色块，把刚才换过颜色的两个一起往下平移一点，距离一样。其他的别动。", "swatch_lower"},
			{"如果把下面两个改成蓝色，会有几个蓝色的？只回答，先别改。", "swatch_still"},
			{"现在就把下面那两个都改回蓝色，位置别动。", "swatch_restore"},
			{"刚才哪几个变了，哪几个一直没动？只说结果。", "swatch_still"},
		}},
	}
}

func TestInstalledCollections(t *testing.T) { installedTrials(t, collectionCases()) }
