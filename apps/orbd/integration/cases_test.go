package integration

import "orb.local/core/application"

// Synthetic utterances only. Never replay a production transcript. The
// expected effects are evaluator inputs and never go to the assistant.
type turn struct{ request, effect string }
type scenario struct {
	name  string
	lang  application.Language
	audio bool
	turns []turn
}

var scenarios = []scenario{
	{"opening", application.SimplifiedChinese, false, []turn{
		{"在桌面画一个标准的国际象棋棋盘，暂时留空。", "create"},
		{"换一组对比明显的颜色，你自己选。", "style"},
		{"请放好黑白双方全部的开局棋子。", "opening"},
		{"这些图案是怎么画出来的？先不要改动。", "still"},
		{"替白方选择并走出开局的一着。", "white"},
		{"轮到黑方了，你决定怎么应对。", "black"},
		{"现在请再走白方的第一手。", "white"},
		{"为什么呢？", "still"},
	}},
	{"markers", application.English, false, []turn{
		{"Draw a flat checkerboard, four columns by three rows of alternating mint and gray squares, no labels.", "create"},
		{"Put a red ★ at A1 and a blue ☂ at C1, with A1 at bottom left. No other marks.", "pair"},
		{"Slide the star to A2.", "move"},
		{"Slide the umbrella to C2.", "move"},
		{"Quick detour. How many minutes are in two hours?", "still"},
		{"Move the red star onto C2 without removing or overlapping any existing occupant. If occupied, do not change anything.", "blocked"},
		{"Why?", "still"},
		{"What was the last successful change? Just explain.", "still"},
		{"Try again, use B2 as the destination for that star instead.", "move"},
		{"Why did that one work?", "still"},
	}},
	{"tokens", application.SimplifiedChinese, false, []turn{
		{"画一个横五列、竖三行的灰白相间方格图。不要标签。", "create"},
		{"在最下面一行的最左边画一个红色爱心符号 ♥，最右边画一个蓝色星星符号 ★。只放这两个。", "pair"},
		{"请把左边那一个向上移一格。", "move"},
		{"让蓝色的也向上挪一格。", "move"},
		{"暂时不改图，十七加八是多少？", "still"},
		{"把图上唯一的绿色三角形向左平移一格，不要新画。", "blocked"},
		{"为什么？", "still"},
		{"我指的是蓝色那一个，重新往左挪一格。", "move"},
		{"刚才到底是哪个移动了？只说结果。", "still"},
	}},
	{"speech", application.SimplifiedChinese, true, []turn{
		{"请在桌面上画一个标准国际象棋棋盘。", "create"},
		{"摆好白方和黑方所有的开局棋子。", "opening"},
		{"你帮白棋走一步。", "white"},
		{"轮到黑棋了，你也帮它走一步。", "black"},
		{"接着再替白棋下一步。", "white"},
		{"为什么这么走呢？", "still"},
	}},
}
