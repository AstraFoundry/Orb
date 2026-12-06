module orb.local/orbd

go 1.27.3

require (
	github.com/coder/acp-go-sdk v0.20.0
	github.com/coder/websocket v1.8.14
	github.com/pelletier/go-toml/v2 v2.4.3
	modernc.org/sqlite v1.64.0
	orb.local/core v0.0.0
	orb.local/desktop v0.0.0
)

replace orb.local/core => ../../packages/core

replace orb.local/desktop => ../desktop
