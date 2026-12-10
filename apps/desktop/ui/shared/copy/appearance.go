package copy

// The Appearance section of Settings (ADR 028). The vocabulary's names are
// keyed by their value, "orb.mood.happy", so the page lists whatever the
// orbstyle contract holds; TestAppearanceCopy keeps every value named.
const (
	Appearance         Key = "appearance.title"
	AppearanceMaterial Key = "appearance.material"
	AppearanceColor    Key = "appearance.color"
	AppearanceColorD   Key = "appearance.color.d"
	AppearanceDefault  Key = "appearance.default"
	AppearanceEyes     Key = "appearance.eyes"
	AppearanceMood     Key = "appearance.mood"
	AppearanceMoodD    Key = "appearance.mood.d"
	AppearanceLively   Key = "appearance.lively"
	AppearanceLivelyD  Key = "appearance.lively.d"
	AppearanceCalm     Key = "appearance.calm"
	AppearanceNatural  Key = "appearance.natural"
	AppearanceBright   Key = "appearance.bright"
	AppearanceReset    Key = "appearance.reset"
	AppearancePreview  Key = "appearance.preview"
)

// Vocab is the key naming a value of the orbstyle vocabulary: kind is
// "material", "eyes", "mood" or "gesture".
func Vocab(kind, value string) Key { return Key("orb." + kind + "." + value) }

func init() {
	for k, v := range map[Key]string{
		Appearance: "Appearance", AppearanceMaterial: "Material", AppearanceColor: "Color",
		AppearanceColorD: "Orb glows in this color while it listens.", AppearanceDefault: "Orb yellow",
		AppearanceEyes: "Eyes", AppearanceMood: "Resting mood", AppearanceMoodD: "The face Orb returns to between moments. Orb can also choose its own look when you ask it to.",
		AppearanceLively: "Liveliness", AppearanceLivelyD: "How often Orb blinks and glances around on its own.",
		AppearanceCalm: "Calm", AppearanceNatural: "Natural", AppearanceBright: "Lively",
		AppearanceReset: "Reset", AppearancePreview: "Play a gesture",

		"orb.material.ceramic": "Ceramic", "orb.material.glass": "Glass", "orb.material.pearl": "Pearl",
		"orb.material.metal": "Metal", "orb.material.clay": "Clay",
		"orb.eyes.capsule": "Capsule", "orb.eyes.round": "Round", "orb.eyes.visor": "Visor", "orb.eyes.none": "No face",
		"orb.mood.neutral": "Neutral", "orb.mood.attentive": "Attentive", "orb.mood.happy": "Happy", "orb.mood.laughing": "Laughing",
		"orb.mood.excited": "Excited", "orb.mood.surprised": "Surprised", "orb.mood.curious": "Curious", "orb.mood.confused": "Confused",
		"orb.mood.thinking": "Thinking", "orb.mood.proud": "Proud", "orb.mood.shy": "Shy", "orb.mood.sad": "Sad",
		"orb.mood.determined": "Determined", "orb.mood.unimpressed": "Unimpressed", "orb.mood.suspicious": "Suspicious",
		"orb.mood.sleepy": "Sleepy", "orb.mood.love": "Smitten", "orb.mood.wink": "Winking",
	} {
		en[k] = v
	}
	for k, v := range map[Key]string{
		Appearance: "外观", AppearanceMaterial: "材质", AppearanceColor: "颜色",
		AppearanceColorD: "Orb 聆听时亮起的颜色。", AppearanceDefault: "Orb 黄",
		AppearanceEyes: "眼睛", AppearanceMood: "默认神情", AppearanceMoodD: "Orb 平时回到的表情。你让它换个样子时，它也会自己挑。",
		AppearanceLively: "灵动程度", AppearanceLivelyD: "Orb 自己眨眼、四处张望的频率。",
		AppearanceCalm: "安静", AppearanceNatural: "自然", AppearanceBright: "活泼",
		AppearanceReset: "恢复默认", AppearancePreview: "做个动作",

		"orb.material.ceramic": "陶瓷", "orb.material.glass": "玻璃", "orb.material.pearl": "珍珠",
		"orb.material.metal": "金属", "orb.material.clay": "黏土",
		"orb.eyes.capsule": "胶囊", "orb.eyes.round": "圆眼", "orb.eyes.visor": "面罩", "orb.eyes.none": "不显示",
		"orb.mood.neutral": "平静", "orb.mood.attentive": "专注", "orb.mood.happy": "开心", "orb.mood.laughing": "大笑",
		"orb.mood.excited": "兴奋", "orb.mood.surprised": "惊讶", "orb.mood.curious": "好奇", "orb.mood.confused": "困惑",
		"orb.mood.thinking": "思考", "orb.mood.proud": "得意", "orb.mood.shy": "害羞", "orb.mood.sad": "难过",
		"orb.mood.determined": "坚定", "orb.mood.unimpressed": "不以为然", "orb.mood.suspicious": "怀疑",
		"orb.mood.sleepy": "困倦", "orb.mood.love": "心动", "orb.mood.wink": "眨眼",
	} {
		zh[k] = v
	}
}
