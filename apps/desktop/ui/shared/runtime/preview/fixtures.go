package preview

// LiteXML documents of the preview's goals and posts, in English and
// Simplified Chinese. They follow the preview's goals: the upload race fixed
// and reviewed on one worktree, dark mode being added to settings, and
// mode, a MyGo release Orb watches, and a suggested morning CI check.

const goalUploadEN = `<goal version="1" id="g-upload-race" status="needs-you" status-detail="Waiting for permission to run the upload tests">
<headline>Fix the flaky upload test</headline>
<why>CI fails the upload suite about one run in five.</why>
<steps>
<step title="Reproduce the failure">Reproduced locally with <code>-count=200</code>.</step>
<step title="Find the race">The retry loop closes <code>done</code> twice.</step>
<step title="Fix and confirm">Guarded with <code>sync.Once</code>; the tests wait on you.</step>
</steps>
<evidence><ref session="s-codex" seq="1-5" files="upload/retry.go"/></evidence>
</goal>`

const goalUploadZH = `<goal version="1" id="g-upload-race" status="needs-you" status-detail="等待许可运行上传测试">
<headline>修复不稳定的上传测试</headline>
<why>CI 上的上传测试大约五次失败一次。</why>
<steps>
<step title="复现失败">用 <code>-count=200</code> 在本地复现了。</step>
<step title="找到竞态">重试循环把 <code>done</code> 关闭了两次。</step>
<step title="修复并确认">用 <code>sync.Once</code> 做了保护，测试在等你。</step>
</steps>
<evidence><ref session="s-codex" seq="1-5" files="upload/retry.go"/></evidence>
</goal>`

const goalDarkEN = `<goal version="1" id="g-dark-mode" status="active">
<headline>Add dark mode to settings</headline>
<why>The settings window is the last screen without a dark appearance.</why>
<evidence session="s-claude" seq="1-3"/>
</goal>`

const goalDarkZH = `<goal version="1" id="g-dark-mode" status="active">
<headline>给设置页加上深色模式</headline>
<why>设置窗口是最后一个没有深色外观的界面。</why>
<evidence session="s-claude" seq="1-3"/>
</goal>`

const postUploadEN = `<post version="1" id="p-upload-race" topic="goal:g-upload-race" goal="g-upload-race" kind="deliverable" rank="blocking">
<headline>Upload race fixed; the tests wait on you</headline>
<why>The fix is confirmed once you let Orb run <code>pnpm test --filter upload</code>.</why>
<takeaways>
<li>The retry loop closed <code>done</code> on both the timeout and the error path.</li>
<li>A <code>sync.Once</code> guard closes it exactly once. One line changed.</li>
<li>Cursor reviewed the diff and agrees.</li>
</takeaways>
<section title="What changed">
<p>The second close panicked about <b>one run in five</b> on CI. <evidence session="s-codex" seq="4-5" files="upload/retry.go"/></p>
<diff branch="orb/upload-race-a1b2" worktree="~/code/orb/.worktrees/upload-race-a1b2" added="1" removed="1" files="1"/>
<codeblock id="fix" lang="go">once.Do(func() { close(done) })
return err</codeblock>
<details summary="Why not errgroup?"><p>It would also work, but it reshapes the loop. The guard keeps the change to one line.</p></details>
</section>
<section title="Failures per 100 CI runs">
<chart>{"version":1,"type":"line","x":"run","series":[{"key":"fail","label":"Failures per 100 runs"}],"data":[{"run":"Nov 30","fail":22},{"run":"Dec 1","fail":18},{"run":"Dec 2","fail":24},{"run":"Dec 3","fail":20},{"run":"Dec 4","fail":16},{"run":"Dec 5","fail":21},{"run":"Dec 6","fail":19},{"run":"a1b2","fail":0}]}</chart>
</section>
<section title="Retry loop">
<mermaid>flowchart LR
A[Upload chunk] --> B{Timed out?}
B -->|yes| C[Close done once]
B -->|no| D{Error?}
D -->|yes| C
D -->|no| E[Next chunk]</mermaid>
</section>
<ask id="run-tests" recommend="allow">
<option value="allow">Allow once</option>
<option value="always">Always allow</option>
<option value="reject">Not now</option>
</ask>
</post>`

const postUploadZH = `<post version="1" id="p-upload-race" topic="goal:g-upload-race" goal="g-upload-race" kind="deliverable" rank="blocking">
<headline>上传竞态已修好，测试在等你</headline>
<why>你允许 Orb 运行 <code>pnpm test --filter upload</code> 之后，才能确认修复。</why>
<takeaways>
<li>重试循环在超时和出错两条路径上都关闭了 <code>done</code>。</li>
<li>用 <code>sync.Once</code> 保证只关闭一次，只改了一行。</li>
<li>Cursor 审查了改动，结论一致。</li>
</takeaways>
<section title="改了什么">
<p>第二次关闭在 CI 上大约<b>每五次就 panic 一次</b>。<evidence session="s-codex" seq="4-5" files="upload/retry.go"/></p>
<diff branch="orb/upload-race-a1b2" worktree="~/code/orb/.worktrees/upload-race-a1b2" added="1" removed="1" files="1"/>
<codeblock id="fix" lang="go">once.Do(func() { close(done) })
return err</codeblock>
<details summary="为什么不用 errgroup？"><p>也能解决，但要重写整个循环。现在的保护只改一行。</p></details>
</section>
<section title="每 100 次 CI 运行的失败次数">
<chart>{"version":1,"type":"line","x":"run","series":[{"key":"fail","label":"每 100 次失败"}],"data":[{"run":"11/30","fail":22},{"run":"12/1","fail":18},{"run":"12/2","fail":24},{"run":"12/3","fail":20},{"run":"12/4","fail":16},{"run":"12/5","fail":21},{"run":"12/6","fail":19},{"run":"a1b2","fail":0}]}</chart>
</section>
<section title="重试循环">
<mermaid>flowchart LR
A[上传分片] --> B{超时？}
B -->|是| C[只关闭一次 done]
B -->|否| D{出错？}
D -->|是| C
D -->|否| E[下一个分片]</mermaid>
</section>
<ask id="run-tests" recommend="allow">
<option value="allow">允许一次</option>
<option value="always">总是允许</option>
<option value="reject">先不要</option>
</ask>
</post>`

const postReviewEN = `<post version="1" id="p-pr-142" topic="review:pr-142" goal="g-upload-race" kind="deliverable" rank="speak">
<headline>PR #142 has one real bug, in the cache key</headline>
<why>English pages can reach Chinese readers until the cache key includes the locale.</why>
<takeaways>
<li>The cache key ignores the locale.</li>
<li><code>fetchAll</code> swallows its error.</li>
<li>A stray <code>console.log</code> in <code>feed.ts</code>.</li>
</takeaways>
<table>
<tr><th>Finding</th><th>Severity</th><th>File</th></tr>
<tr><td>Cache key ignores the locale</td><td>Bug</td><td><code>src/cache.ts</code></td></tr>
<tr><td><code>fetchAll</code> swallows its error</td><td>Nit</td><td><code>src/api.ts</code></td></tr>
<tr><td>Stray <code>console.log</code></td><td>Nit</td><td><code>src/feed.ts</code></td></tr>
</table>
<evidence session="s-cursor" seq="2" files="src/cache.ts,src/api.ts,src/feed.ts"/>
<ask id="pr-142-next" recommend="all">
<option value="all">Fix all three</option>
<option value="bug">Fix the bug only</option>
<option value="author">Leave it to the author</option>
</ask>
</post>`

const postReviewZH = `<post version="1" id="p-pr-142" topic="review:pr-142" goal="g-upload-race" kind="deliverable" rank="speak">
<headline>PR #142 有一个真问题，在缓存键上</headline>
<why>缓存键加上语言之前，中文读者可能拿到英文页面。</why>
<takeaways>
<li>缓存键忽略了语言。</li>
<li><code>fetchAll</code> 吞掉了错误。</li>
<li><code>feed.ts</code> 里多了一个 <code>console.log</code>。</li>
</takeaways>
<table>
<tr><th>问题</th><th>严重程度</th><th>文件</th></tr>
<tr><td>缓存键忽略了语言</td><td>Bug</td><td><code>src/cache.ts</code></td></tr>
<tr><td><code>fetchAll</code> 吞掉了错误</td><td>小问题</td><td><code>src/api.ts</code></td></tr>
<tr><td>多余的 <code>console.log</code></td><td>小问题</td><td><code>src/feed.ts</code></td></tr>
</table>
<evidence session="s-cursor" seq="2" files="src/cache.ts,src/api.ts,src/feed.ts"/>
<ask id="pr-142-next" recommend="all">
<option value="all">三处都修</option>
<option value="bug">只修 bug</option>
<option value="author">留给作者</option>
</ask>
</post>`

const postDarkEN = `<post version="1" id="p-dark-mode" topic="goal:g-dark-mode" goal="g-dark-mode" kind="brief" rank="quiet">
<headline>Dark mode switch is halfway in</headline>
<why>The switch is being wired into Settings. Nothing needs you yet.</why>
<takeaways>
<li>Settings and the sidebar follow Sunbeam's dark palette.</li>
<li>Session and onboarding screens are next.</li>
</takeaways>
<chart>{"version":1,"type":"bar","x":"area","series":[{"key":"done","label":"Themed"},{"key":"left","label":"Left"}],"data":[{"area":"Settings","done":3,"left":1},{"area":"Sidebar","done":2,"left":0},{"area":"Session","done":1,"left":2},{"area":"Onboarding","done":0,"left":2}]}</chart>
<evidence session="s-claude" seq="2-3" files="ui/pages/settings/general.go"/>
</post>`

const postDarkZH = `<post version="1" id="p-dark-mode" topic="goal:g-dark-mode" goal="g-dark-mode" kind="brief" rank="quiet">
<headline>深色模式开关做了一半</headline>
<why>开关正在接进设置页，暂时不需要你。</why>
<takeaways>
<li>设置页和侧栏已经跟随 Sunbeam 的深色色板。</li>
<li>接下来是会话页和引导页。</li>
</takeaways>
<chart>{"version":1,"type":"bar","x":"area","series":[{"key":"done","label":"已适配"},{"key":"left","label":"待适配"}],"data":[{"area":"设置","done":3,"left":1},{"area":"侧栏","done":2,"left":0},{"area":"会话","done":1,"left":2},{"area":"引导","done":0,"left":2}]}</chart>
<evidence session="s-claude" seq="2-3" files="ui/pages/settings/general.go"/>
</post>`

const postMyGoEN = `<post version="1" id="p-mygo-092" topic="feed:f-watch" kind="watch" rank="speak">
<headline>MyGo 0.9.2 is out</headline>
<why>It fixes text input under IME composition, the bug behind dropped characters when typing Chinese.</why>
<takeaways>
<li>New: <code>Window.SetVibrancy</code> on Windows.</li>
<li>Fixed: text input during IME composition.</li>
</takeaways>
<section title="Upgrade cost">
<p>Orb pins <code>v0.8.3</code>, so this crosses two minor versions. <a href="https://github.com/egoist/mygo/releases">Release notes</a></p>
</section>
<alert type="info">Run <code>make snapshots</code> after upgrading; text shaping changed.</alert>
<ask id="upgrade-mygo" recommend="branch">
<option value="branch">Upgrade on a branch</option>
<option value="wait">Wait for 0.9.3</option>
</ask>
</post>`

const postMyGoZH = `<post version="1" id="p-mygo-092" topic="feed:f-watch" kind="watch" rank="speak">
<headline>MyGo 发布了 0.9.2</headline>
<why>它修复了输入法组字时的文本输入问题，也就是输入中文时丢字的原因。</why>
<takeaways>
<li>新增：Windows 上的 <code>Window.SetVibrancy</code>。</li>
<li>修复：输入法组字时的文本输入。</li>
</takeaways>
<section title="升级成本">
<p>Orb 锁定在 <code>v0.8.3</code>，要跨两个小版本。<a href="https://github.com/egoist/mygo/releases">发布说明</a></p>
</section>
<alert type="info">升级后运行 <code>make snapshots</code>，文字排版有变化。</alert>
<ask id="upgrade-mygo" recommend="branch">
<option value="branch">在分支上升级</option>
<option value="wait">等 0.9.3</option>
</ask>
</post>`

const postIdeaEN = `<post version="1" id="p-ci-check" topic="trigger:t-ci" kind="idea" rank="quiet">
<headline>Check CI every weekday at 9:00?</headline>
<why>You asked about CI three mornings in a row. I'd look and speak up only when something's red.</why>
<chart>{"version":1,"type":"pie","x":"repo","series":[{"key":"asks","label":"Mornings you asked"}],"data":[{"repo":"orb","asks":3},{"repo":"arion","asks":2},{"repo":"telo","asks":1}]}</chart>
<ask id="ci-check" recommend="yes">
<option value="yes">Set it up</option>
<option value="no">No thanks</option>
</ask>
</post>`

const postIdeaZH = `<post version="1" id="p-ci-check" topic="trigger:t-ci" kind="idea" rank="quiet">
<headline>工作日每天 9:00 检查 CI？</headline>
<why>你连续三天早上问 CI 的情况。我可以去看，只有变红时才告诉你。</why>
<chart>{"version":1,"type":"pie","x":"repo","series":[{"key":"asks","label":"你问过的早晨"}],"data":[{"repo":"orb","asks":3},{"repo":"arion","asks":2},{"repo":"telo","asks":1}]}</chart>
<ask id="ci-check" recommend="yes">
<option value="yes">好的</option>
<option value="no">不用了</option>
</ask>
</post>`

// A plugin Orb made for itself, waiting for the user (ADR 031): what it
// adds, what it may do, and how it did on its checks. Turning it on is
// answered here, in the Feed, and nowhere else.
const postPluginEN = `<post version="1" id="p-plugin-pr-radar" topic="plugin:pr-radar" kind="idea" rank="speak">
<headline>Show reviews waiting on you on Home?</headline>
<why>You opened GitHub to check review requests 6 times this week. I made PR radar to put them on Home.</why>
<section title="It would">
<ul><li>Reach <code>api.github.com</code> with your GitHub token</li><li>Add a card to Home</li></ul>
</section>
<p>Passed 5 of 5 checks. You can turn it off or undo it any time in Plugins.</p>
<ask id="plugin-pr-radar" recommend="on">
<option value="on">Turn on</option>
<option value="not-now">Not now</option>
</ask>
</post>`

const postPluginZH = `<post version="1" id="p-plugin-pr-radar" topic="plugin:pr-radar" kind="idea" rank="speak">
<headline>在首页显示等你审查的 PR？</headline>
<why>这周你打开 GitHub 查看审查请求 6 次。我做了 PR 雷达，把它们放在首页。</why>
<section title="它会">
<ul><li>用你的 GitHub token 访问 <code>api.github.com</code></li><li>在首页加一张卡片</li></ul>
</section>
<p>5 项检查全部通过。随时可以在插件里关闭或撤销。</p>
<ask id="plugin-pr-radar" recommend="on">
<option value="on">开启</option>
<option value="not-now">暂不</option>
</ask>
</post>`

// The superagent's offer to take over another agent's setup: an ask in the
// Feed, never a step the user has to go through (ADR 012).
const postInheritEN = `<post version="1" id="p-inherit-claude" topic="inherit:claude" kind="idea" rank="speak">
<headline>Bring over your Claude Code setup?</headline>
<why>Orb can use what you already set up there.</why>
<section title="Connectors">
<ul><li><code>context7</code></li><li><code>deepwiki</code></li></ul>
</section>
<section title="Skills">
<ul><li><code>frontend-design</code></li><li><code>gh-cli</code></li></ul>
</section>
<section title="Instructions">
<ul><li><code>CLAUDE.md</code></li></ul>
</section>
<ask id="inherit" recommend="bring">
<option value="bring">Bring it over</option>
<option value="later">Not now</option>
</ask>
</post>`

const postInheritZH = `<post version="1" id="p-inherit-claude" topic="inherit:claude" kind="idea" rank="speak">
<headline>要把 Claude Code 的配置继承过来吗？</headline>
<why>你在那里配好的，Orb 也可以直接用。</why>
<section title="连接器">
<ul><li><code>context7</code></li><li><code>deepwiki</code></li></ul>
</section>
<section title="技能">
<ul><li><code>frontend-design</code></li><li><code>gh-cli</code></li></ul>
</section>
<section title="指令">
<ul><li><code>CLAUDE.md</code></li></ul>
</section>
<ask id="inherit" recommend="bring">
<option value="bring">继承过来</option>
<option value="later">暂不</option>
</ask>
</post>`

const goalTripEN = `<goal version="1" id="g-trip-flights" status="needs-you" status-detail="Waiting for you to pick a flight">
<headline>Book flights for the Tokyo trip</headline>
<why>Two flights fit the dates; they differ in price and arrival time.</why>
</goal>`

const goalTripZH = `<goal version="1" id="g-trip-flights" status="needs-you" status-detail="等你选航班">
<headline>订东京行程的机票</headline>
<why>有两个航班符合日期，价格和到达时间不同。</why>
</goal>`
