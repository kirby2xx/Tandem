module tandem

go 1.26.0

require (
	github.com/jchv/go-webview2 v0.0.0
	github.com/tc-hib/winres v0.0.0
	golang.org/x/sys v0.51.0
)

require (
	github.com/nfnt/resize v0.0.0
	golang.org/x/image v0.12.0
)

require github.com/jchv/go-winloader v0.0.0

replace (
	github.com/jchv/go-webview2 => ../vendor-src/go-webview2
	github.com/jchv/go-winloader => ../vendor-src/go-winloader
	github.com/nfnt/resize => ../vendor-src/resize
	github.com/tc-hib/winres => ../vendor-src/winres
	golang.org/x/image => ../vendor-src/image
	golang.org/x/sys => ../vendor-src/sys
)
