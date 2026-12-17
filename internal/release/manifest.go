// Package release contains the small amount of release metadata shared by the
// client and server updaters. Network access and installation stay in cmd/.
package release

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const (
	Client = "client"
	Server = "server"
)

var (
	semver         = `(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})`
	namePattern    = regexp.MustCompile(`^Duo-(Client|Server)-v(` + semver + `)-Win64\.zip$`)
	sumPattern     = regexp.MustCompile(`^([a-f0-9]{64})  (Duo-(?:Client|Server)-v` + semver + `-Win64\.zip)$`)
	versionPattern = regexp.MustCompile(`^` + semver + `$`)
)

// Package identifies an immutable installer artifact without tying it to a
// particular download URL or release tag.
type Package struct {
	Kind    string
	Version string
	Name    string
	Digest  string
}

func Same(a, b Package) bool {
	return a.Kind == b.Kind && a.Version == b.Version && a.Name == b.Name && a.Digest == b.Digest
}

func ValidVersion(v string) bool {
	return versionPattern.MatchString(v)
}

// ParsePackageName recognizes only the two Windows installer names built by
// the release workflow. The returned kind is "client" or "server".
func ParsePackageName(name string) (kind, version string, ok bool) {
	m := namePattern.FindStringSubmatch(name)
	if m == nil {
		return "", "", false
	}
	return strings.ToLower(m[1]), m[2], true
}

// ParseChecksums reads the complete sha256sum-format manifest. Any unexpected
// or duplicate line is an error: a partially parsed manifest must never select
// a package by itself.
func ParseChecksums(data []byte) ([]Package, error) {
	var packages []Package
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		m := sumPattern.FindStringSubmatch(line)
		if m == nil {
			return nil, errors.New("校验清单格式错误")
		}
		kind, version, ok := ParsePackageName(m[2])
		if !ok || seen[m[2]] {
			return nil, errors.New("校验清单包含重复或无效的安装包")
		}
		seen[m[2]] = true
		packages = append(packages, Package{Kind: kind, Version: version, Name: m[2], Digest: m[1]})
	}
	if len(packages) == 0 {
		return nil, errors.New("校验清单为空")
	}
	return packages, nil
}

// Select returns the only package of the requested kind.
func Select(packages []Package, kind string) (Package, error) {
	var selected Package
	found := 0
	for _, p := range packages {
		if p.Kind == kind {
			selected = p
			found++
		}
	}
	if found != 1 {
		return Package{}, errors.New("校验清单缺少唯一的安装包")
	}
	return selected, nil
}

// Newer compares validated numeric versions without integer overflow.
func Newer(a, b string) bool {
	if !ValidVersion(a) || !ValidVersion(b) {
		return false
	}
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := range left {
		x, _ := strconv.Atoi(left[i])
		y, _ := strconv.Atoi(right[i])
		if x != y {
			return x > y
		}
	}
	return false
}
