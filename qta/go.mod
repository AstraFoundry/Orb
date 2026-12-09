module orb.local/qta

go 1.27.3

require (
	golang.org/x/sys v0.49.0
	orb.local/core v0.0.0
	orb.local/orbd v0.0.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/k2-fsa/sherpa-onnx-go-macos/v2 v2.0.3 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0 // indirect
	orb.local/desktop v0.0.0 // indirect
)

replace orb.local/core => ../packages/core

replace orb.local/desktop => ../apps/desktop

replace orb.local/orbd => ../apps/orbd
