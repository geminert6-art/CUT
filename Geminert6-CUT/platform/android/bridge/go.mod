module github.com/geminert6-art/cut/androidbridge

go 1.26.0

require (
	github.com/geminert6-art/cut v0.0.0
	github.com/geminert6-art/cut/bundle v0.0.0
	github.com/geminert6-art/suite-format v0.0.0
	golang.org/x/mobile v0.0.0-20261210021432-8278c22f72ca
)

replace github.com/geminert6-art/cut => ../../..

replace github.com/geminert6-art/cut/bundle => ../../../bundle

replace github.com/geminert6-art/suite-format => ../../../../Geminert6-Suite-Format

tool golang.org/x/mobile/cmd/gobind
