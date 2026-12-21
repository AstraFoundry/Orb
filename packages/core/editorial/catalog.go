package editorial

// CatalogSource describes a public index. Topics are canonical reader interests,
// keywords are local aliases and never become part of a request URL.
type CatalogSource struct {
	ID, Name, URL    string
	Topics, Keywords []string
	Lang             string
}

// Catalog returns fresh slices in stable tie-break order. Muse inspired the
// prompt UI (ADR 045). Orb resolves preferences to public URLs locally.
func Catalog() []CatalogSource {
	return []CatalogSource{
		{"hugging-face", "Hugging Face Blog", "https://huggingface.co/blog/feed.xml",
			[]string{"AI"}, []string{"ml", "machine learning", "llm", "llms", "language model", "language models", "transformers", "inference", "open weights", "hugging face", "ai agents", "agents", "人工智能", "机器学习", "大模型", "大语言模型", "智能体", "模型推理"}, "en"},
		{"google-research", "Google Research", "https://research.google/blog/rss/",
			[]string{"AI"}, []string{"ml", "machine learning", "artificial intelligence", "deep learning", "llm", "llms", "neural networks", "multimodal", "人工智能", "机器学习", "深度学习", "大模型", "多模态"}, "en"},
		{"openai", "OpenAI News", "https://openai.com/news/rss.xml",
			[]string{"AI"}, []string{"openai", "chatgpt", "machine learning", "llm", "llms", "language models", "ai agents", "人工智能", "机器学习", "大模型", "智能体"}, "en"},
		{"cloudflare", "Cloudflare Blog", "https://blog.cloudflare.com/rss/",
			[]string{"Systems"}, []string{"networking", "distributed systems", "databases", "infrastructure", "low latency systems", "network latency", "cdn", "cloudflare", "分布式", "网络工程", "数据库", "基础设施", "低延迟系统", "网络延迟"}, "en"},
		{"gregg", "Brendan Gregg", "https://www.brendangregg.com/blog/rss.xml",
			[]string{"Systems"}, []string{"systems performance", "linux performance", "linux", "kernel", "profiling", "observability", "ebpf", "tracing", "operating systems", "系统性能", "性能优化", "内核", "操作系统", "可观测性"}, "en"},
		{"jvns", "Julia Evans", "https://jvns.ca/atom.xml",
			[]string{"Systems"}, []string{"linux", "networking", "dns", "debugging", "shell scripting", "操作系统", "网络工程", "调试工具"}, "en"},
		{"go", "The Go Blog", "https://go.dev/blog/feed.atom",
			[]string{"Go"}, []string{"golang", "goroutines", "go programming", "go language", "go语言"}, "en"},
		{"rust", "Rust Blog", "https://blog.rust-lang.org/feed.xml",
			[]string{"Rust"}, []string{"rustlang", "rustc", "compilers", "programming languages", "rust语言", "编译器"}, "en"},
		{"lobsters", "Lobsters", "https://lobste.rs/rss",
			[]string{"DevTools"}, []string{"developer tools", "developer tooling", "github", "git", "ci/cd", "ide", "coding agents", "software engineering", "开发工具", "编程工具", "开发者工具", "软件工程", "开源"}, "en"},
		{"arxiv-speech", "arXiv Audio and Speech Processing", "https://rss.arxiv.org/rss/eess.AS",
			[]string{"Speech"}, []string{"speech recognition", "voice synthesis", "speech synthesis", "asr", "tts", "speech-to-text", "text-to-speech", "whisper", "webrtc", "语音识别", "语音合成", "声音合成", "声学"}, "en"},
		{"arxiv-sound", "arXiv Sound", "https://rss.arxiv.org/rss/cs.SD",
			[]string{"Speech"}, []string{"speech recognition", "speech synthesis", "asr", "tts", "audio processing", "语音识别", "语音合成", "音频处理"}, "en"},
		{"smashing", "Smashing Magazine", "https://www.smashingmagazine.com/feed/",
			[]string{"Design"}, []string{"ui design", "user interface design", "product design", "product management", "ux", "usability", "user experience", "user research", "css", "frontend", "accessibility", "typography", "设计", "产品经理", "用户体验", "用户研究", "产品管理", "前端", "界面设计", "无障碍", "排版"}, "en"},
		{"schneier", "Schneier on Security", "https://www.schneier.com/feed/atom/",
			[]string{"Security"}, []string{"cybersecurity", "vulnerabilities", "vulnerability", "infosec", "appsec", "privacy", "网络安全", "信息安全", "软件安全", "安全研究", "漏洞", "隐私保护"}, "en"},
		{"quanta", "Quanta Magazine", "https://www.quantamagazine.org/feed/",
			[]string{"Science"}, []string{"physics", "mathematics", "astronomy", "biology", "quantum", "科学", "物理", "数学", "天文", "生物学", "量子"}, "en"},
		{"spectrum", "IEEE Spectrum", "https://spectrum.ieee.org/feeds/feed.rss",
			[]string{"Hardware"}, []string{"gpu", "gpus", "cpu", "chips", "semiconductors", "robotics", "electronics", "硬件", "芯片", "半导体", "机器人", "电子工程"}, "en"},
		{"infoq-cn", "InfoQ China", "https://www.infoq.cn/feed",
			[]string{"Chinese Tech"}, []string{"infoq", "chinese engineering", "中国科技", "中文技术", "中文科技", "国内科技", "科技新闻", "技术资讯", "软件架构", "云原生", "开源技术", "技术架构", "系统架构", "后端开发", "工程实践"}, "zh-Hans"},
	}
}
