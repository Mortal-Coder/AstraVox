// Package duo exposes the same client version used by the release packager.
package duo

import (
	_ "embed"
	"encoding/json"
)

//go:embed release.json
var manifest []byte

func ClientVersion() string {
	var v struct{ Client string }
	if json.Unmarshal(manifest, &v) != nil || v.Client == "" {
		panic("invalid release.json")
	}
	return v.Client
}
