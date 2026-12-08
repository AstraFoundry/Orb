module orb.local/orbd

go 1.27.3

require (
	github.com/AstraFoundry/republic v0.0.0-20261105155216-01d51f6604f5
	github.com/coder/acp-go-sdk v0.20.0
	github.com/coder/websocket v1.8.14
	github.com/k2-fsa/sherpa-onnx-go-macos/v2 v2.0.3
	github.com/pelletier/go-toml/v2 v2.4.3
	modernc.org/sqlite v1.64.0
	orb.local/core v0.0.0
	orb.local/desktop v0.0.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.2 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

replace orb.local/core => ../../packages/core

replace orb.local/desktop => ../desktop
