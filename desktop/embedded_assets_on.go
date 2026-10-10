//go:build singlefile

package main

import _ "embed"

//go:embed bundle/payload.zip
var applicationPayload []byte

func bundledPayload() []byte { return applicationPayload }
