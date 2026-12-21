package cascade

import (
	"orb.local/core/protocol"
	"regexp"
	"strings"
)

// The selector can emit a launch even when the named application is
// only the first part of the request. Keep the complete task in that case.
var (
	appAction       = regexp.MustCompile(`(?i)(?:并且?|然后|再|接着|之后|里面?|中|上面?)?\s*(?:打开|进入|访问|搜|查找|输入|点击|选择|切换|创建|新建|前往|浏览|播放|写|编辑|设置为)|\b(?:then|and|visit|navigate|go to|search|open|type|click|select|create|play|write|edit)\b|^\s*[-/→>:：]\s*\S`)
	inApp           = regexp.MustCompile(`(?i)(?:打开|访问|搜|输入|点击|查找|播放|新建|进入|前往).+(?:使用|用|在)\s*$|\b(?:open|search|visit|type|navigate|play|find|create)\s+.+\s+(?:in|using|with)\s+$`)
	browserSearch   = regexp.MustCompile(`(?i)^\s*(?:(?:好[的吧]?|然后|接着|再|请|你|帮我|给我|就在这里|在这里)[,， ]*)*(?:搜(?:索)?(?:一下|一搜)?|查一下|(?:please )?(?:search(?: for)?|look up|google)\s+)\s*[^,，。？！?!\s]`)
	veto            = regexp.MustCompile(`(?i)不要|不用|别再|别打开|不许|取消|停止|先别|不要再|\b(?:don['’]t|never|cancel|stop|do not|without)\b`)
	independent     = regexp.MustCompile(`(?i)后台|委派|研究报告|调研|交给|\b(?:agent|background|delegate|report|research)\b`)
	pane            = regexp.MustCompile(`(?i)^(?:wi[-‑ ]?fi|无线局域网|蓝牙|网络|vpn|bluetooth|network|电池|显示器|通用|辅助功能|外观|隐私与安全性)$`)
	explicitBrowser = regexp.MustCompile(`(?i)^(?:请|你|帮我|给我|现在|先|\s|please )*(?:在|用|使用|打开|启动|open |launch |use |in )\s*(Safari|Google Chrome|Chrome|Firefox|Microsoft Edge|系统设置|System Settings)`)
)

func desktopRoute(c turnContext, request, app string) turnContext {
	if c.Mode != "launch" && c.Mode != "control" && c.Mode != "work" {
		return c
	}
	if veto.MatchString(request) {
		if c.Mode == "launch" || c.Subject != "" {
			return turnContext{Mode: "conversation"}
		}
		return c
	}
	if c.Mode == "launch" && app == "com.apple.systempreferences" && pane.MatchString(c.Subject) {
		c.Mode, c.Subject, c.boundApp = "control", "", app
		return c
	}
	if protocol.BrowserApp(app) && browserSearch.MatchString(request) && !independent.MatchString(request) && !strings.ContainsAny(request, "?？") {
		c.Mode, c.Subject, c.boundApp = "control", "", app
		return c
	}
	if c.Mode == "work" {
		return c
	}
	if match := explicitBrowser.FindStringSubmatch(request); len(match) > 0 && appAction.MatchString(request[len(match[0]):]) {
		c.Mode, c.Subject = "control", match[1]
	}
	if c.Subject == "" {
		return c
	}
	before, after, ok := strings.Cut(strings.ToLower(request), strings.ToLower(c.Subject))
	if !ok {
		return c
	} // Launch dispatch will require a verbatim name.
	if c.Mode == "launch" && (appAction.MatchString(after) || inApp.MatchString(before)) {
		c.Mode = "control"
	}
	return c
}
